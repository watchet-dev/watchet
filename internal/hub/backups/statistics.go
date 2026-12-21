package backups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type BackupSummary struct {
	Jobs    int64 `json:"jobs"`
	OK      int64 `json:"ok"`
	Failed  int64 `json:"failed"`
	Missed  int64 `json:"missed"`
	Running int64 `json:"running"`
	// Latest holds at most 5 runs of the counted jobs, newest first.
	Latest []LatestRun `json:"latest"`
}

// LatestRun is a run on the dashboard; At is when it finished, else started, else was queued.
type LatestRun struct {
	RunID  string `json:"run_id"`
	JobID  string `json:"job_id"`
	Name   string `json:"name"`
	Server string `json:"server"`
	Status string `json:"status"`
	At     int64  `json:"at_ms"`
}

func (s *Service) Dashboard(ctx context.Context, workspace string) (any, error) {
	return dashboardBackups(ctx, s.db.Reader(), workspace)
}

type RepoUsage struct {
	RepoID     string `json:"repo_id"`
	ServerName string `json:"server_name"`
	Archived   bool   `json:"archived"`
	UsedBytes  int64  `json:"used_bytes"`
	TrashBytes int64  `json:"trash_bytes"`
}

type WorkspaceUsage struct {
	UsedBytes  int64       `json:"used_bytes"`
	TrashBytes int64       `json:"trash_bytes"`
	LimitBytes int64       `json:"limit_bytes"`
	Repos      []RepoUsage `json:"repos"`
}

func (s *Service) WorkspaceUsage(ctx context.Context, workspace string) (WorkspaceUsage, error) {
	q := s.db.Reader()
	limit, err := backupBudget(ctx, q, workspace)
	if err != nil {
		return WorkspaceUsage{}, err
	}
	repos, err := listStorageRepos(ctx, q, workspace)
	if err != nil {
		return WorkspaceUsage{}, err
	}
	if repos == nil {
		repos = []RepoUsage{}
	}
	out := WorkspaceUsage{LimitBytes: limit, Repos: repos}
	s.policy.mu.Lock()
	defer s.policy.mu.Unlock()
	for i := range out.Repos {
		repo := &out.Repos[i]
		if state := s.policy.repos[repo.RepoID]; state != nil && !state.repo.purged {
			repo.UsedBytes, repo.TrashBytes = state.used, state.trash
			out.UsedBytes += state.used
			out.TrashBytes += state.trash
		}
	}
	return out, nil
}

// quotaBytes is the backup_gb quota usage of a workspace in bytes, counted as a reservation counts it.
func (s *Service) quotaBytes(_ context.Context, _ db.Querier, workspace string) (int64, error) {
	s.policy.mu.Lock()
	defer s.policy.mu.Unlock()
	return s.policy.workspaceBytes(workspace), nil
}

type HubUsage struct {
	UsedBytes    int64 `json:"used_bytes"`
	TrashBytes   int64 `json:"trash_bytes"`
	FreeBytes    int64 `json:"free_bytes"`
	TotalBytes   int64 `json:"total_bytes"`
	ReserveBytes int64 `json:"reserve_bytes"`
}

func (s *Service) HubUsage() (HubUsage, error) {
	free, total, reserve, err := s.policy.diskSpace()
	if err != nil {
		return HubUsage{}, err
	}
	used, trash := s.policy.usageTotals()
	return HubUsage{UsedBytes: used, TrashBytes: trash, FreeBytes: free, TotalBytes: total, ReserveBytes: reserve}, nil
}

func (p *storagePolicy) usageTotals() (used, trash int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, state := range p.repos {
		if !state.repo.place.ownBucket() {
			used += state.used
			trash += state.trash
		}
	}
	return used, trash
}

type storageOperation int

const (
	storageCreate storageOperation = iota
	storageRead
	storageList
	storageDelete
)

var (
	storageOperations = [...]string{"create", "read", "list", "delete"}
	storageResults    = [...]string{"ok", "refused", "error"}
)

type storageMetrics struct {
	requests [len(storageOperations)][len(storageResults)]atomic.Uint64
	uploads  atomic.Int64
}

func (s *Storage) observeRequest(op storageOperation) func(int) {
	return func(status int) {
		result := 2
		switch {
		case status >= 200 && status < 300:
			result = 0
		case status == http.StatusForbidden, status == http.StatusLengthRequired, status == http.StatusRequestEntityTooLarge,
			status == http.StatusTooManyRequests, status == http.StatusInsufficientStorage:
			result = 1
		}
		s.metrics.requests[op][result].Add(1)
	}
}

// WriteMetrics reports request results, repository bytes and uploads using fixed labels.
func (s *Storage) WriteMetrics(w io.Writer) {
	for op, name := range storageOperations {
		for result, outcome := range storageResults {
			_, _ = fmt.Fprintf(w, "watchet_backup_requests_total{op=%q,result=%q} %d\n",
				name, outcome, s.metrics.requests[op][result].Load())
		}
	}
	used, trash := s.policy.usageTotals()
	_, _ = fmt.Fprintf(w, "watchet_backup_storage_bytes{kind=\"used\"} %d\nwatchet_backup_storage_bytes{kind=\"trash\"} %d\n", used, trash)
	_, _ = fmt.Fprintf(w, "watchet_backup_uploads_in_flight %d\n", s.metrics.uploads.Load())
}
