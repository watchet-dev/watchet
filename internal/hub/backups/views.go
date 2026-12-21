package backups

import (
	"context"
	"encoding/json"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

type SourceDetails struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Docker   string `json:"docker"`
	Database string `json:"database"`
	Present  bool   `json:"present"`
	Error    string `json:"error"`
}

type SourceView struct {
	SourceDetails
	ServerID    string `json:"server_id"`
	ServerName  string `json:"server_name"`
	ToolVersion string `json:"tool_version"`
	JobID       string `json:"job_id"`
	Updated     int64  `json:"updated"`
}

type JobView struct {
	ID                   string        `json:"id"`
	ServerID             string        `json:"server_id"`
	ServerName           string        `json:"server_name"`
	TimeZone             string        `json:"time_zone"`
	Label                *string       `json:"label"`
	Source               SourceDetails `json:"source"`
	Enabled              bool          `json:"enabled"`
	Schedule             string        `json:"schedule"`
	NextRunMS            *int64        `json:"next_run_ms"`
	Retention            Retention     `json:"retention"`
	RetentionPending     *Retention    `json:"retention_pending"`
	RetentionEffectiveMS *int64        `json:"retention_effective_ms"`
	TimeoutS             int           `json:"timeout_s"`
	ShrinkAlert          bool          `json:"shrink_alert"`
	LastStatus           string        `json:"last_status"`
	LastRunMS            *int64        `json:"last_run_ms"`
	LastSuccessMS        *int64        `json:"last_success_ms"`
	LastSizeBytes        *int64        `json:"last_size_bytes"`
	MissedSinceMS        *int64        `json:"missed_since_ms"`
	SnapshotCount        int64         `json:"snapshot_count"`
	ActiveRunID          *string       `json:"active_run_id"`
}

type RepoView struct {
	maintenanceID         *string
	ID                    string      `json:"id"`
	ServerID              string      `json:"server_id"`
	ServerName            string      `json:"server_name"`
	ServerLive            bool        `json:"server_live"`
	ResticVersion         string      `json:"restic_version"`
	InitializedMS         *int64      `json:"initialized_ms"`
	PasswordConfirmedMS   *int64      `json:"password_confirmed_ms"`
	UsedBytes             int64       `json:"used_bytes"`
	TrashBytes            int64       `json:"trash_bytes"`
	UnknownSnapshots      int64       `json:"unknown_snapshots"`
	LastMaintenanceMS     *int64      `json:"last_maintenance_ms"`
	LastMaintenanceOK     *bool       `json:"last_maintenance_ok"`
	LastMaintenanceError  string      `json:"last_maintenance_error"`
	LastMaintenanceLog    string      `json:"last_maintenance_log"`
	LastCheckMS           *int64      `json:"last_check_ms"`
	LastCheckOK           *bool       `json:"last_check_ok"`
	MaintenanceActive     bool        `json:"maintenance_active"`
	MaintenanceAlertsOpen bool        `json:"maintenance_alerts_open"`
	Window                *WindowView `json:"window"`
	LargeCleanupAllowed   bool        `json:"large_cleanup_allowed"`
	ArchivedMS            *int64      `json:"archived_ms"`
	ArchivedReason        *string     `json:"archived_reason"`
	RepoURL               *string     `json:"repo_url"`
	// Target, Storage and the rest say where the repository is (S14-API-1).
	Target   string  `json:"target"`
	TargetID *string `json:"target_id"`
	Storage  string  `json:"storage"`
	Location string  `json:"location"`
	Frozen   bool    `json:"frozen"`
	Moving   bool    `json:"moving"`
}

type WindowView struct {
	OpenMS  int64  `json:"open_ms"`
	CloseMS *int64 `json:"close_ms"`
	Held    bool   `json:"held"`
	Allowed bool   `json:"allowed"`
}

type ListFilter struct {
	Server, Status                    string
	AfterServer, AfterSource, AfterID string
	BeforeMS                          int64
	Limit                             int
}

func (s *Service) ListSources(ctx context.Context, workspace string, f ListFilter) ([]SourceView, error) {
	q := s.db.Reader()
	if err := validateListServer(ctx, q, workspace, f.Server); err != nil {
		return nil, err
	}
	return listSources(ctx, q, workspace, f)
}

func (s *Service) ListJobs(ctx context.Context, workspace string, f ListFilter) ([]JobView, error) {
	q := s.db.Reader()
	if err := validateListServer(ctx, q, workspace, f.Server); err != nil {
		return nil, err
	}
	return listJobs(ctx, q, workspace, f, s.clock.Now())
}

func (s *Service) JobView(ctx context.Context, q db.Querier, workspace, id string) (JobView, error) {
	return readJobView(ctx, q, workspace, id, s.clock.Now())
}

func (s *Service) ListRuns(ctx context.Context, workspace, job string, f ListFilter) ([]Run, error) {
	q := s.db.Reader()
	if _, err := ReadJob(ctx, q, workspace, job); err != nil {
		return nil, err
	}
	return listRuns(ctx, q, workspace, job, f)
}

// RecentRuns returns the newest limit runs of each job, in the order of ListRuns (S5-API-11).
func (s *Service) RecentRuns(ctx context.Context, workspace string, jobs []string, limit int) (map[string][]Run, error) {
	q := s.db.Reader()
	out := make(map[string][]Run, len(jobs))
	for _, job := range jobs {
		if _, err := ReadJob(ctx, q, workspace, job); err != nil {
			return nil, err
		}
		runs, err := listRuns(ctx, q, workspace, job, ListFilter{Limit: limit})
		if err != nil {
			return nil, err
		}
		if runs == nil {
			runs = []Run{}
		}
		out[job] = runs
	}
	return out, nil
}

func (s *Service) ListSnapshots(ctx context.Context, workspace, job, repo string, f ListFilter) ([]Snapshot, error) {
	q := s.db.Reader()
	if job != "" {
		if _, err := ReadJob(ctx, q, workspace, job); err != nil {
			return nil, err
		}
	} else if _, err := visibleRepo(ctx, q, workspace, repo); err != nil {
		return nil, err
	}
	return listSnapshots(ctx, q, workspace, job, repo, f)
}

func (s *Service) ListRepos(ctx context.Context, workspace string, f ListFilter) ([]RepoView, error) {
	q := s.db.Reader()
	if err := validateListServer(ctx, q, workspace, f.Server); err != nil {
		return nil, err
	}
	views, err := listRepoViews(ctx, q, workspace, f, s.clock.Now(), s.repoURL)
	if err != nil {
		return nil, err
	}
	return views, s.completeRepoViews(ctx, q, workspace, views)
}

func (s *Service) repoURL(server string) *string {
	if config := s.AgentConfig(server); config != nil {
		return &config.RepoURL
	}
	return nil
}

func (s *Service) repoView(ctx context.Context, q db.Querier, workspace, id string) (RepoView, error) {
	view, err := readRepoView(ctx, q, workspace, id, s.clock.Now(), s.repoURL)
	if err != nil {
		return RepoView{}, err
	}
	views := []RepoView{view}
	err = s.completeRepoViews(ctx, q, workspace, views)
	return views[0], err
}

func (s *Service) setActiveMaintenance(ctx context.Context, q db.Querier, workspace string, views []RepoView) error {
	var ids []string
	for _, view := range views {
		if view.maintenanceID != nil {
			ids = append(ids, *view.maintenanceID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	active, err := s.gateway.ActiveCommandIDs(ctx, q, workspace, ids)
	if err != nil {
		return err
	}
	for i := range views {
		if id := views[i].maintenanceID; id != nil {
			views[i].MaintenanceActive = active[*id]
		}
	}
	return nil
}

func populateJobView(view *JobView, retention string, pending *string, now time.Time) error {
	if err := json.Unmarshal([]byte(retention), &view.Retention); err != nil {
		return err
	}
	if pending != nil {
		if err := json.Unmarshal([]byte(*pending), &view.RetentionPending); err != nil {
			return err
		}
	}
	view.TimeZone = "UTC" // schedules are UTC whatever zone the agent reports (S5-SCH-1)
	if view.Enabled {
		if schedule, err := jobs.Cron(view.Schedule, time.UTC); err == nil {
			if next := schedule.Next(now); !next.IsZero() {
				ms := next.UnixMilli()
				view.NextRunMS = &ms
			}
		}
	}
	return nil
}
