package backups

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
)

type backupResult struct {
	OK         *bool  `json:"ok"`
	Error      string `json:"error"`
	DumpBytes  *int64 `json:"dump_bytes"`
	AddedBytes *int64 `json:"added_bytes"`
	DurationMS *int64 `json:"duration_ms"`
	LogTail    string `json:"log_tail"`
	Snapshot   *struct {
		ID      string `json:"id"`
		ShortID string `json:"short_id"`
		File    string `json:"file"`
		Time    *int64 `json:"time"`
		Size    *int64 `json:"size"`
	} `json:"snapshot"`
}

var shortSnapshot = regexp.MustCompile(`^[0-9a-f]{8}$`)

func (result backupResult) validSuccess(source string) bool {
	if result.Snapshot == nil || !validFileHash(result.Snapshot.ID) || !shortSnapshot.MatchString(result.Snapshot.ShortID) ||
		result.Snapshot.Time == nil || !validUnixSeconds(*result.Snapshot.Time) || !nonnegative(result.Snapshot.Size) ||
		!nonnegative(result.DumpBytes) || !nonnegative(result.AddedBytes) || !nonnegative(result.DurationMS) {
		return false
	}
	file := result.Snapshot.File
	return file == source+".dump" || file == source+".sql" || file == source+".sqlite"
}

func nonnegative(value *int64) bool { return value != nil && *value >= 0 }

func jobEvent(job scheduleJob, kind, reason string) alerting.Event {
	name := job.source
	if job.label != "" {
		name = job.label
	}
	return alerting.Event{
		WorkspaceID: job.workspace, SourceType: "backup_job", SourceID: job.job,
		SourceName: name + " @ " + job.serverName, Kind: kind, Severity: alerting.Critical, Reason: reason,
		URL: "/w/" + job.slug + "/backups/" + job.job,
	}
}

func (s *Service) onRunResult(ctx context.Context, tx *db.Tx, peer gateway.Peer, command gateway.CommandResult) error {
	id, err := runByCommand(ctx, tx, peer.WorkspaceID, peer.ServerID, command.ID)
	if errors.Is(err, db.ErrNotFound) {
		slog.InfoContext(ctx, "backup result has no run", "command_id", command.ID)
		return nil
	}
	if err != nil {
		return err
	}
	run, err := ReadRun(ctx, tx, peer.WorkspaceID, id)
	if err != nil || run.Status == "success" {
		return err
	}
	job, err := scheduleJobByID(ctx, tx, peer.WorkspaceID, run.JobID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var result backupResult
	decodeErr := json.Unmarshal(command.Result, &result)
	if command.State == "done" && decodeErr == nil && result.OK != nil && *result.OK && result.validSuccess(job.source) {
		snapshot, err := s.runSnapshot(ctx, tx, job, result)
		if err != nil {
			return err
		}
		if snapshot.Present {
			return s.runSucceeded(ctx, tx, job, run, result, snapshot)
		}
		arrived := false
		result.OK, result.Error = &arrived, "the snapshot is not in the hub's storage"
	}
	if run.Status == "failed" || run.Status == "outcome_unknown" && command.State == "outcome_unknown" {
		return nil
	}
	return s.runFailed(ctx, tx, job, run, command, result, decodeErr)
}

// runSnapshot is the snapshot that a run reports. On the hub disk it is present only when its file is there (S5-RES-1).
func (s *Service) runSnapshot(ctx context.Context, tx *db.Tx, job scheduleJob, result backupResult) (Snapshot, error) {
	repo, err := repoForAgent(ctx, tx, job.workspace, job.server)
	if err != nil {
		return Snapshot{}, err
	}
	now := tx.Now().UnixMilli()
	item := result.Snapshot
	snapshot := Snapshot{
		RepoID: repo.id, SnapshotID: item.ID, ShortID: item.ShortID, SourceName: job.source,
		FileName: item.File, JobID: &job.job, TimeMS: *item.Time * 1000, SizeBytes: *item.Size, ReceivedMS: now, Present: true,
	}
	if at, ok := s.landed.get(repo.id, item.ID); ok {
		snapshot.ReceivedMS = at.UnixMilli()
	} else if repo.place.onDisk() {
		info, err := diskObjects{base: s.base, server: repo.server}.stat(ctx, objectRef{"snapshots", item.ID})
		switch {
		case err == nil:
			snapshot.ReceivedMS = info.received.UnixMilli()
		case notExist(err) || errors.Is(err, errNotRegular):
			snapshot.Present = false
		default: // the disk, not the run: reconcile corrects presence
			slog.WarnContext(ctx, "cannot read a reported backup snapshot", "repo_id", repo.id, "error", err)
		}
	}
	// A bucket is not read inside a database write: the file landed before a restart, the run reports it, and
	// reconcile corrects presence (S14-STO-7).
	return snapshot, nil
}

func (s *Service) runSucceeded(ctx context.Context, tx *db.Tx, job scheduleJob, run Run, result backupResult, snapshot Snapshot) error {
	run.Status, run.SnapshotID, run.DurationMS, run.DumpBytes, run.AddedBytes = "success", &snapshot.SnapshotID, result.DurationMS, result.DumpBytes, result.AddedBytes
	run.Error = ""
	run.LogTail = limitedText(result.LogTail, 4096)
	if err := finishRun(ctx, tx, run); err != nil {
		return err
	}
	if err := insertSnapshot(ctx, tx, snapshot); err != nil {
		return err
	}
	if err := s.checkShrink(ctx, tx, job, run); err != nil {
		return err
	}
	if err := s.policy.alerts.Resolve(ctx, tx, jobEvent(job, "backup_failed", "backup succeeded")); err != nil {
		return err
	}
	return s.policy.alerts.Resolve(ctx, tx, jobEvent(job, "backup_missed", "backup succeeded"))
}

func (s *Service) runFailed(ctx context.Context, tx *db.Tx, job scheduleJob, run Run, command gateway.CommandResult, result backupResult, decodeErr error) error {
	run.Status = "failed"
	if command.State == "outcome_unknown" {
		run.Status = "outcome_unknown"
	}
	run.Error = result.Error
	if command.State == "done" && (decodeErr != nil || result.OK == nil || *result.OK) {
		run.Error = "invalid result"
	}
	if run.Error == "" {
		run.Error = command.Error
	}
	if run.Error == "" {
		run.Error = "backup failed"
	}
	if refusal := s.policy.lastRefusal(job.server, run.CreatedMS, tx.Now()); refusal != "" {
		run.Error = refusal
	}
	run.Error, run.LogTail = limitedText(run.Error, 500), limitedText(result.LogTail, 4096)
	if nonnegative(result.DurationMS) {
		run.DurationMS = result.DurationMS
	} else if run.StartedMS != nil {
		elapsed := max(0, tx.Now().UnixMilli()-*run.StartedMS)
		run.DurationMS = &elapsed
	}
	if err := finishRun(ctx, tx, run); err != nil {
		return err
	}
	if !job.enabled || !job.present {
		return nil // no later run would close the alert (S5-RES-2)
	}
	return s.policy.alerts.Open(ctx, tx, jobEvent(job, "backup_failed", limitedText(run.Error, 300)))
}

func (p *storagePolicy) lastRefusal(server string, start int64, now time.Time) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, state := range p.repos {
		if state.repo.server != server || state.refusal.code == "" || state.refusal.at < start || state.refusal.at > now.UnixMilli() {
			continue
		}
		if text, ok := targetRefusals[state.refusal.code]; ok {
			return text
		}
		reason := "hub disk space low"
		if state.refusal.code == "storage_quota" {
			reason = "workspace storage limit reached"
		}
		return "storage refused by hub: " + reason
	}
	return ""
}

func validFileHash(name string) bool {
	return len(name) == 64 && strings.Trim(name, "0123456789abcdef") == ""
}

const (
	landedLifetime = 24 * time.Hour
	// maxLandedSnapshots is per repository: a run's result follows its upload, so only the newest matter.
	maxLandedSnapshots = 1000
)

// landedSnapshots remembers when snapshot files were stored, for the run result that names them (S14-STO-7).
type landedSnapshots struct {
	mu    sync.Mutex
	repos map[string]*landedRepo
}

type landedRepo struct {
	at    map[string]time.Time
	order []landedSnapshot // oldest first
}

type landedSnapshot struct {
	name string
	at   time.Time
}

// add drops what has expired from the old end of each repository's list, and the oldest of a full one.
func (l *landedSnapshots) add(repo, name string, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, landed := range l.repos {
		for len(landed.order) > 0 && at.Sub(landed.order[0].at) > landedLifetime {
			landed.dropOldest()
		}
		if len(landed.order) == 0 {
			delete(l.repos, id)
		}
	}
	landed := l.repos[repo]
	if landed == nil {
		if l.repos == nil {
			l.repos = map[string]*landedRepo{}
		}
		landed = &landedRepo{at: map[string]time.Time{}}
		l.repos[repo] = landed
	}
	if len(landed.order) == maxLandedSnapshots {
		landed.dropOldest()
	}
	landed.at[name] = at
	landed.order = append(landed.order, landedSnapshot{name, at})
}

func (r *landedRepo) dropOldest() {
	oldest := r.order[0]
	r.order = r.order[1:]
	// A name stored again since has a newer entry further on.
	if r.at[oldest.name].Equal(oldest.at) {
		delete(r.at, oldest.name)
	}
}

func (l *landedSnapshots) get(repo, name string) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	landed := l.repos[repo]
	if landed == nil {
		return time.Time{}, false
	}
	at, ok := landed.at[name]
	return at, ok
}
