package backups

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

const runCommand = "backup.run"

var (
	ErrBackupRunning = errors.New("backup is already active")
	ErrInvalidState  = errors.New("backup is unavailable in the current state")
	ErrBadBackup     = errors.New("invalid backup settings")
	ErrAgentOffline  = gateway.ErrAgentOffline
	// ErrHubStorageOff refuses new dumps in hub storage for a workspace whose hub admin turned it off (S14-HST-2).
	ErrHubStorageOff = errors.New("hub storage is off for this workspace: set up its own bucket")
	// ErrProposerLeft refuses a storage change whose proposer may no longer make one (S14-TGT-3).
	ErrProposerLeft = errors.New("the member who proposed the change may no longer manage backups: propose it again")
)

// Service owns scheduling, results and the metadata for repositories served by Storage.
type Service struct {
	*Storage
	minKeepLast int
	machineURL  func() string
	maintained  maintainedRepos
	// reconcileSoon reconciles a repository apart from its caller.
	reconcileSoon func(ctx context.Context, repo string)
}

func NewService(storage *Storage, minKeepLast int, machineURL func() string) *Service {
	return &Service{Storage: storage, minKeepLast: minKeepLast, machineURL: machineURL}
}

func (s *Service) RegisterScheduling(runner *jobs.Runner) error {
	if err := s.gateway.OnReport("backup.agent_status", s.agentStatus); err != nil {
		return err
	}
	if err := s.gateway.RegisterConfig("backup", func(_ context.Context, server string) (any, error) {
		return s.AgentConfig(server), nil
	}); err != nil {
		return err
	}
	if err := s.gateway.OnResult(runCommand, s.onRunResult); err != nil {
		return err
	}
	if err := s.gateway.OnLateResult(runCommand, s.onRunResult); err != nil {
		return err
	}
	if err := s.gateway.OnProgress(runCommand, s.onRunProgress); err != nil {
		return err
	}
	if err := s.registerMaintained(runner); err != nil {
		return err
	}
	s.policy.maintenanceResult = s.onMaintenanceResult
	for _, job := range []jobs.Job{
		{Name: "backups_schedule", Schedule: jobs.Every(30 * time.Second), Timeout: 25 * time.Second, Run: s.Schedule},
		{Name: "backups_missed", Schedule: jobs.Every(5 * time.Minute), Timeout: time.Minute, Run: s.CheckMissed},
		{Name: "backups_maintain", Schedule: jobs.Every(time.Minute), Timeout: 45 * time.Second, Run: s.ScheduleMaintenance},
		{Name: "backups_retention", Schedule: jobs.Every(10 * time.Minute), Timeout: time.Minute, Run: s.ApplyPendingRetention},
	} {
		if err := runner.Register(job); err != nil {
			return err
		}
	}
	return nil
}

type AgentConfig struct {
	RepoURL string `json:"repo_url"`
}

func (s *Service) AgentConfig(server string) *AgentConfig {
	if s.machineURL == nil || !validRepositoryServer(server) {
		return nil
	}
	if machine := strings.TrimSuffix(s.machineURL(), "/"); machine != "" {
		return &AgentConfig{RepoURL: machine + "/api/watchet/restic/" + server + "/"}
	}
	return nil
}

// maxReportedSources is the most sources of one agent's status report.
const maxReportedSources = 100

// reportedSources stops decoding one source after the limit, which invalidField then refuses.
type reportedSources []reportedSource

func (s *reportedSources) UnmarshalJSON(raw []byte) error {
	list, err := proto.DecodeList[reportedSource](raw, maxReportedSources)
	*s = list
	return err
}

type reportedStatus struct {
	ResticVersion string `json:"restic_version"`
	Repo          *struct {
		Initialized         bool   `json:"initialized"`
		PasswordConfirmedAt *int64 `json:"password_confirmed_at"`
	} `json:"repo"`
	Sources reportedSources `json:"sources"`
	// SourcesError replaces the list when the agent cannot use its source file (S5-SRC-4).
	SourcesError string `json:"sources_error"`
}

type reportedSource struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Docker      string `json:"docker"`
	Database    string `json:"database"`
	Error       string `json:"error"`
	ToolVersion string `json:"tool_version"`
}

var sourcePattern = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)

func (report reportedStatus) invalidField() string {
	switch {
	case report.Repo == nil:
		return "repo"
	case len(report.ResticVersion) > 200:
		return "restic_version"
	case report.Sources == nil && report.SourcesError == "" || len(report.Sources) > maxReportedSources:
		return "sources"
	case report.Repo.PasswordConfirmedAt != nil && !validUnixSeconds(*report.Repo.PasswordConfirmedAt):
		return "password_confirmed_at"
	}
	seen := make(map[string]bool, len(report.Sources))
	for _, source := range report.Sources {
		switch {
		case !sourcePattern.MatchString(source.Name) || seen[source.Name]:
			return "name"
		case source.Type != "postgres" && source.Type != "mysql" && source.Type != "sqlite":
			return "type"
		case len(source.Docker) > 128:
			return "docker"
		case len(source.Database) > 255:
			return "database"
		case len(source.ToolVersion) > 200:
			return "tool_version"
		}
		seen[source.Name] = true
	}
	return ""
}

func (s *Service) agentStatus(ctx context.Context, tx *db.Tx, peer gateway.Peer, _ string, data json.RawMessage) error {
	report, invalid := decodeAgentStatus(data)
	if invalid != "" {
		slog.WarnContext(ctx, "invalid backup agent status", "field", invalid, "server_id", peer.ServerID)
		return nil
	}
	// With hub storage off the server has no repository until its workspace has its own bucket (S14-HST-3).
	refused, err := hubStorageRefused(ctx, tx, peer.WorkspaceID)
	if err != nil {
		return err
	}
	if !refused {
		if err := createRepo(ctx, tx, s.clock, peer.WorkspaceID, peer.ServerID, s.hub != nil); err != nil {
			return err
		}
	}
	var confirmed *int64
	if report.Repo.PasswordConfirmedAt != nil {
		ms := *report.Repo.PasswordConfirmedAt * 1000
		confirmed = &ms
	}
	if err := updateRepoStatus(ctx, tx, peer.WorkspaceID, peer.ServerID, limitedText(report.ResticVersion, 200), confirmed); err != nil {
		return err
	}
	if report.SourcesError != "" {
		return setSourcesError(ctx, tx, peer.ServerID, limitedText(report.SourcesError, 500))
	}
	return s.updateSources(ctx, tx, peer, report.Sources)
}

func decodeAgentStatus(data json.RawMessage) (reportedStatus, string) {
	var status reportedStatus
	if json.Unmarshal(data, &status) != nil {
		return status, "data"
	}
	return status, status.invalidField()
}

// noteSourceRemoved tells once that an enabled job makes no backups any more (S5-ALR-6).
func (s *Service) noteSourceRemoved(ctx context.Context, tx *db.Tx, workspace, id string) error {
	job, err := scheduleJobByID(ctx, tx, workspace, id)
	if err != nil {
		return err
	}
	event := jobEvent(job, "backup_source_removed", "the agent no longer reports it")
	event.Severity = alerting.Warning
	return s.policy.alerts.Notify(ctx, tx, event)
}

func (s *Service) updateSources(ctx context.Context, tx *db.Tx, peer gateway.Peer, sources []reportedSource) error {
	existing, err := reportedSourceRows(ctx, tx, peer.ServerID)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(sources))
	for _, source := range sources {
		seen[source.Name] = true
	}
	known := make(map[string]bool, len(existing))
	for _, old := range existing {
		known[old.name] = true
		if old.present && !seen[old.name] {
			if err := setSourceAbsent(ctx, tx, old.id); err != nil {
				return err
			}
			if old.jobID != "" {
				if err := s.policy.alerts.ResolveAll(ctx, tx, "backup_job", old.jobID, "source removed"); err != nil {
					return err
				}
			}
			if old.enabled {
				if err := s.noteSourceRemoved(ctx, tx, peer.WorkspaceID, old.jobID); err != nil {
					return err
				}
			}
		}
	}
	count := len(existing)
	for _, source := range sources {
		if !known[source.Name] {
			if count >= 100 {
				removed, err := deleteOldestSource(ctx, tx, peer.ServerID, sources)
				if err != nil {
					return err
				}
				if !removed {
					slog.WarnContext(ctx, "backup source limit reached", "server_id", peer.ServerID)
					continue
				}
				count--
			}
			count++
		}
		source.Error = limitedText(source.Error, 500)
		source.ToolVersion = limitedText(source.ToolVersion, 200)
		source.Database = limitedText(source.Database, 255)
		source.Docker = limitedText(source.Docker, 128)
		if err := upsertReportedSource(ctx, tx, s.clock, peer.ServerID, source); err != nil {
			return err
		}
	}
	return nil
}

func validUnixSeconds(seconds int64) bool {
	const limit = int64(1<<63-1) / 1000
	return seconds >= -limit && seconds <= limit
}

func limitedText(value string, limit int) string {
	value = redact.String(value)
	if len(value) <= limit {
		return value
	}
	for !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit]
}
