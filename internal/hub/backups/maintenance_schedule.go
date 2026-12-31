package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

const maintenanceCron = "0 4 * * 0"

type maintenanceTarget struct {
	repo             policyRepo
	archived         bool
	slot             *int64
	command, request *string
	window           maintenanceWindow
}

type maintenancePolicy struct {
	Source string    `json:"source"`
	Keep   Retention `json:"keep"`
}

type maintenanceArgs struct {
	Policies []maintenancePolicy `json:"policies"`
	Days     int                 `json:"keep_within_days"`
	Subset   int                 `json:"check_subset_pct"`
}

func (s *Service) maintenanceArgs(ctx context.Context, q db.Querier, server string) (maintenanceArgs, error) {
	policies, err := repositoryPolicies(ctx, q, server, s.minKeepLast)
	return maintenanceArgs{Policies: policies, Days: s.policy.config.MinKeepDays + 1, Subset: 5}, err
}

func (s *Service) ScheduleMaintenance(ctx context.Context) error {
	targets, err := maintainableRepos(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	name := func(repo policyRepo) string { return "backup repository " + repo.id }
	return jobs.Each(ctx, targets, name, func(ctx context.Context, key policyRepo) error {
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.claimMaintenance(ctx, tx, key.workspace, key.id) })
	})
}

func (s *Service) claimMaintenance(ctx context.Context, tx *db.Tx, workspace, id string) error {
	target, err := maintenanceRepo(ctx, tx, workspace, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil || target.archived {
		return err
	}
	now := tx.Now()
	schedule, err := jobs.Cron(maintenanceCron, time.UTC)
	if err != nil {
		return err
	}
	slot := latestSlot(schedule, now)
	if slot.IsZero() || !now.Before(slot.Add(24*time.Hour)) || target.slot != nil && *target.slot >= slot.UnixMilli() {
		return nil
	}
	if blocked, err := s.maintenanceActive(ctx, tx, target); err != nil || blocked {
		return err
	}
	stamp := slot.UnixMilli()
	_, err = s.sendMaintenance(ctx, tx, target, &stamp, nil, schedule.Next(slot))
	return err
}

func (s *Service) MaintainNow(ctx context.Context, workspace, id string, request *string) (Repo, bool, error) {
	var repo Repo
	var reused bool
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		var err error
		repo, reused, err = s.MaintainNowTx(ctx, tx, workspace, id, request)
		return err
	})
	return repo, reused, err
}

func (s *Service) MaintainNowTx(ctx context.Context, tx *db.Tx, workspace, id string, request *string) (Repo, bool, error) {
	target, err := maintenanceRepo(ctx, tx, workspace, id)
	if err != nil {
		return Repo{}, false, err
	}
	if target.archived {
		return Repo{}, false, ErrInvalidState
	}
	if request != nil && target.request != nil && *request == *target.request {
		repo, err := ReadRepo(ctx, tx, workspace, id)
		return repo, true, err
	}
	if blocked, err := s.maintenanceActive(ctx, tx, target); err != nil || blocked {
		if blocked {
			err = ErrBackupRunning
		}
		return Repo{}, false, err
	}
	if _, err := s.sendMaintenance(ctx, tx, target, nil, request, time.Time{}); err != nil {
		return Repo{}, false, err
	}
	repo, err := ReadRepo(ctx, tx, workspace, id)
	return repo, false, err
}

func (s *Service) maintenanceActive(ctx context.Context, tx *db.Tx, target maintenanceTarget) (bool, error) {
	now := tx.Now().UnixMilli()
	if target.window.open(now) || target.window.closing(now) {
		return true, nil
	}
	if target.command == nil {
		return false, nil
	}
	command, err := s.gateway.GetCommand(ctx, tx, target.repo.workspace, target.repo.server, *target.command)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return command.State == "pending" || command.State == "sent" || command.State == "acked", err
}

func (s *Service) sendMaintenance(ctx context.Context, tx *db.Tx, target maintenanceTarget, slot *int64, request *string, until time.Time) (string, error) {
	args, err := s.maintenanceArgs(ctx, tx, target.repo.server)
	if err != nil {
		return "", err
	}
	id, err := s.gateway.SendTx(ctx, tx, target.repo.server, maintenanceCommand, args,
		gateway.SendOpts{TimeoutS: 14400, Redeliver: slot != nil, Until: until})
	if err != nil {
		return "", err
	}
	return id, setMaintenanceCommand(ctx, tx, target.repo.id, id, slot, request)
}

// refreshMaintenance gives a maintenance that waits for its server the current retention (S5-RET-2). One that was
// sent before keeps its arguments, and the storage refuses its snapshot deletes (outdatedMaintenance).
func (s *Service) refreshMaintenance(ctx context.Context, tx *db.Tx, workspace, server string) error {
	record, err := policyRepoForServer(ctx, tx, workspace, server)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil || record.command == nil || record.window.command == *record.command {
		return err
	}
	args, err := s.maintenanceArgs(ctx, tx, server)
	if err != nil {
		return err
	}
	return s.gateway.ReplaceArgsTx(ctx, tx, workspace, server, *record.command, args)
}

// outdatedMaintenance reports a maintenance whose arguments keep less than the retention of its jobs does now.
func (p *storagePolicy) outdatedMaintenance(ctx context.Context, q db.Querier, repo policyRepo, command string) (bool, error) {
	row, err := p.storage.gateway.GetCommand(ctx, q, repo.workspace, repo.server, command)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var args maintenanceArgs
	if err := json.Unmarshal(row.Args, &args); err != nil {
		return false, err
	}
	current, err := repositoryPolicies(ctx, q, repo.server, 0)
	if err != nil {
		return false, err
	}
	sent := make(map[string]Retention, len(args.Policies))
	for _, policy := range args.Policies {
		sent[policy.Source] = policy.Keep
	}
	for _, policy := range current {
		// forget never touches the snapshots of a source that the command does not name.
		if keep, ok := sent[policy.Source]; ok && keep.maximum(policy.Keep) != keep {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) onMaintenanceResult(ctx context.Context, tx *db.Tx, peer gateway.Peer, result gateway.CommandResult) error {
	record, err := policyRepoForServer(ctx, tx, peer.WorkspaceID, peer.ServerID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	body, ok := readMaintenance(result.State, result.Result, result.Error)
	if err := setMaintenanceResult(ctx, tx, record.repo.id, ok, body.CheckOK); err != nil {
		return err
	}
	if !ok {
		outdated, err := s.policy.outdatedMaintenance(ctx, tx, record.repo, result.ID)
		if err != nil {
			return err
		}
		if outdated {
			body.Error = strings.TrimPrefix(body.Error+"; the retention was raised while it ran", "; ")
		}
	}
	now := tx.Now()
	maintenance := repoAlert(record.repo, "backup_maintenance_failed",
		repositoryOutcome(record.repo.name, "Backup maintenance", now, ok, body.Error), now)
	maintenance.Severity = alerting.Warning
	if err := s.maintenanceAlert(ctx, tx, maintenance, ok); err != nil {
		return err
	}
	if body.CheckOK != nil {
		check := repoAlert(record.repo, "backup_check_failed",
			repositoryOutcome(record.repo.name, "Backup check", now, *body.CheckOK, body.CheckError), now)
		if err := s.maintenanceAlert(ctx, tx, check, *body.CheckOK); err != nil {
			return err
		}
	}
	tx.AfterCommitContext(func(ctx context.Context) {
		if err := errors.Join(reconcileWithin(ctx, record, ownBucketLimit, s.reconcileRepository), s.policy.flush(ctx)); err != nil {
			slog.WarnContext(ctx, "backup maintenance reconciliation failed", "repo_id", record.repo.id, "error", err)
		}
	})
	return nil
}

// maintenanceOutcome is the agent's result of backup.maintain.
type maintenanceOutcome struct {
	OK         bool   `json:"ok"`
	CheckOK    *bool  `json:"check_ok"`
	Error      string `json:"error"`
	CheckError string `json:"check_error"`
	LogTail    string `json:"log_tail"`
}

// readMaintenance decodes a final backup.maintain command. A failure without the agent's error (a result that
// never came or does not decode) carries the hub's error of the command instead (S5-MAI-4).
func readMaintenance(state string, result json.RawMessage, hubError string) (maintenanceOutcome, bool) {
	var body maintenanceOutcome
	if json.Unmarshal(result, &body) != nil {
		body = maintenanceOutcome{}
	}
	ok := state == "done" && body.OK
	if !ok && body.Error == "" {
		body.Error = hubError
	}
	return body, ok
}

func repositoryOutcome(name, operation string, at time.Time, ok bool, detail string) string {
	if ok {
		return fmt.Sprintf("%s for %s succeeded at %s", operation, name, at.UTC().Format(time.RFC3339))
	}
	text := fmt.Sprintf("%s for %s failed at %s", operation, name, at.UTC().Format(time.RFC3339))
	if detail != "" {
		text += ": " + detail
	}
	return text
}

func (s *Service) maintenanceAlert(ctx context.Context, tx *db.Tx, event alerting.Event, ok bool) error {
	if ok {
		return s.policy.alerts.Resolve(ctx, tx, event)
	}
	return s.policy.alerts.Open(ctx, tx, event)
}
