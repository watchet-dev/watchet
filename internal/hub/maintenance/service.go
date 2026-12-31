// Package maintenance schedules retention, workspace purge, and SQLite maintenance.
package maintenance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

// Task defines optional transactional rollup and retention work for one module.
type Task struct {
	Name   string
	Rollup func(ctx context.Context, tx *db.Tx, hourStart time.Time) error
	Prune  func(ctx context.Context, now, watermark time.Time) error
}

type purgeHook struct {
	name string
	run  func(context.Context, string) error
}

// Service stores the ordered maintenance registries and health results.
type Service struct {
	db     *db.DB
	clock  clock.Clock
	log    *slog.Logger
	tasks  []Task
	purges []purgeHook
	frozen bool

	mu           sync.RWMutex
	lastSuccess  time.Time
	integrityErr error
}

// New initializes the platform retention task.
func New(d *db.DB, c clock.Clock, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	s := &Service{db: d, clock: c, log: log}
	s.tasks = []Task{{Name: "platform", Prune: s.prune}}
	return s
}

// Start begins the two-hour grace period for the first successful hourly run.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastSuccess = s.clock.Now()
}

// Freeze completes registration.
func (s *Service) Freeze() { s.frozen = true }

// Register adds a task in execution order.
func (s *Service) Register(t Task) error {
	if s.frozen || strings.TrimSpace(t.Name) == "" || len(t.Name) > 64 {
		return errors.New("invalid maintenance task registration")
	}
	for _, existing := range s.tasks {
		if existing.Name == t.Name {
			return errors.New("duplicate maintenance task")
		}
	}
	s.tasks = append(s.tasks, t)
	return nil
}

// RegisterPurge adds an idempotent workspace purge hook in execution order.
func (s *Service) RegisterPurge(name string, run func(context.Context, string) error) error {
	if s.frozen || strings.TrimSpace(name) == "" || run == nil {
		return errors.New("invalid workspace purge registration")
	}
	for _, existing := range s.purges {
		if existing.name == name {
			return errors.New("duplicate workspace purge hook")
		}
	}
	s.purges = append(s.purges, purgeHook{name, run})
	return nil
}

// RegisterJobs adds the UTC maintenance jobs to the hub scheduler.
func (s *Service) RegisterJobs(r *jobs.Runner) error {
	for _, j := range []struct {
		name, schedule string
		timeout        time.Duration
		run            func(context.Context) error
		ownAlert       bool
	}{
		{"maintenance_hourly", "5 * * * *", 50 * time.Minute, s.hourly, true}, // health
		{"maintenance_daily", "15 4 * * *", 10 * time.Minute, s.daily, false},
		{"maintenance_weekly", "30 4 * * 0", 10 * time.Minute, s.weekly, false},
	} {
		schedule, err := jobs.Cron(j.schedule, time.UTC)
		if err != nil {
			return err
		}
		if err := r.Register(jobs.Job{Name: j.name, Schedule: schedule, Timeout: j.timeout, Run: j.run, OwnAlert: j.ownAlert}); err != nil {
			return err
		}
	}
	return nil
}

// RegisterHealth adds the maintenance heartbeat and latest integrity result.
func (s *Service) RegisterHealth(r *health.Registry) error {
	if err := r.Register("maintenance", s.health); err != nil {
		return err
	}
	return r.Register("db_integrity", s.integrity)
}

func (s *Service) hourly(ctx context.Context) error {
	now := s.clock.Now().UTC()
	previous := now.Truncate(time.Hour).Add(-time.Hour)
	var result error
	watermarks := make([]time.Time, len(s.tasks))
	for n, task := range s.tasks {
		mark, err := s.rollup(ctx, task, previous)
		watermarks[n] = mark
		if err != nil {
			result = s.failure(ctx, result, task.Name+" rollup", err)
		}
	}
	for i, task := range s.tasks {
		if task.Prune != nil && !watermarks[i].IsZero() {
			if err := task.Prune(ctx, now, watermarks[i]); err != nil {
				result = s.failure(ctx, result, task.Name+" prune", err)
			}
		}
	}
	if err := s.purge(ctx, now); err != nil {
		result = errors.Join(result, err)
	}
	if err := s.vacuum(ctx); err != nil {
		result = s.failure(ctx, result, "incremental vacuum", err)
	}
	if result == nil {
		s.mu.Lock()
		s.lastSuccess = s.clock.Now()
		s.mu.Unlock()
	}
	return result
}

// vacuum returns a bounded number of free pages an hour; with little free disk space it returns all of them.
func (s *Service) vacuum(ctx context.Context) error {
	for {
		var more bool
		err := s.db.WriteLow(ctx, func(tx *db.Tx) (err error) {
			more, err = vacuum(ctx, tx)
			return err
		})
		if err != nil || !more || !s.db.DiskLow() {
			return err
		}
	}
}

func (s *Service) rollup(ctx context.Context, task Task, previous time.Time) (time.Time, error) {
	mark, err := watermark(ctx, s.db.Reader(), task.Name)
	if err != nil {
		return time.Time{}, err
	}
	first := mark.Add(time.Hour)
	if mark.IsZero() || task.Rollup == nil {
		first = previous
	}
	if !mark.IsZero() && !mark.Before(previous) {
		return mark, nil
	}
	for hour := first; !hour.After(previous); hour = hour.Add(time.Hour) {
		err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
			if task.Rollup != nil {
				if err := task.Rollup(ctx, tx, hour); err != nil {
					return err
				}
			}
			return setWatermark(ctx, tx, task.Name, hour)
		})
		if err != nil {
			return mark, err
		}
		mark = hour
	}
	return mark, nil
}

// inviteRetentionD is how long an invite stays after it was accepted or expired, in days (S1-MNT-7).
const inviteRetentionD = 30

func (s *Service) prune(ctx context.Context, now, mark time.Time) error {
	cfg, err := settings.Get(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	var result error
	for _, p := range []struct {
		name, query string
		days        int
		extra       []any
	}{
		{"incidents", pruneIncidents, cfg.RetentionIncidentsD, []any{now.Add(-alerting.NoticeWindow).UnixMilli()}},
		{"notifications", pruneNotifications, cfg.RetentionNotificationsD, nil},
		{"audit", pruneAudit, cfg.RetentionAuditD, nil},
		{"invites", pruneInvites, inviteRetentionD, nil},
	} {
		cutoff := now.AddDate(0, 0, -p.days)
		if mark.Before(cutoff) {
			cutoff = mark
		}
		for {
			var deleted int64
			err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
				var err error
				deleted, err = deleteChunk(ctx, tx, p.query, append([]any{cutoff.UnixMilli(), chunkSize}, p.extra...)...)
				return err
			})
			if err != nil {
				result = errors.Join(result, fmt.Errorf("%s: %w", p.name, err))
				break
			}
			if deleted < chunkSize {
				break
			}
		}
	}
	return result
}

func (s *Service) purge(ctx context.Context, now time.Time) error {
	ids, err := dueWorkspaces(ctx, s.db.Reader(), now)
	if err != nil {
		return s.failure(ctx, nil, "list due purges", err)
	}
	var result error
	for _, id := range ids {
		if err := s.purgeWorkspace(ctx, id); err != nil {
			result = s.failure(ctx, result, "workspace purge", err)
		}
	}
	return result
}

func (s *Service) purgeWorkspace(ctx context.Context, id string) error {
	for _, purge := range s.purges {
		if err := purge.run(ctx, id); err != nil {
			return fmt.Errorf("purge hook %s: %w", purge.name, err)
		}
	}
	return s.db.WriteLow(ctx, func(tx *db.Tx) error {
		due, err := markPurged(ctx, tx, id)
		if err != nil || !due {
			return err
		}
		count, err := purgePlatformRows(ctx, tx, id)
		if err != nil {
			return err
		}
		_, err = access.InsertAudit(ctx, tx, access.NewAuditEntry{
			Actor: "system", Action: "workspace.purged", WorkspaceID: &id, TargetType: "workspace", TargetID: id,
			Meta: fmt.Sprintf(`{"rows":%d}`, count),
		})
		return err
	})
}

func (s *Service) failure(ctx context.Context, result error, step string, err error) error {
	s.log.WarnContext(ctx, "maintenance step failed", "step", step, "error", err)
	return errors.Join(result, fmt.Errorf("%s: %w", step, err))
}

func (s *Service) daily(ctx context.Context) error {
	return s.db.WriteLow(ctx, func(tx *db.Tx) error { return optimize(ctx, tx) })
}

func (s *Service) weekly(ctx context.Context) error {
	err := db.QuickCheck(ctx, s.db.Reader())
	s.mu.Lock()
	s.integrityErr = err
	s.mu.Unlock()
	return err
}

func (s *Service) health(context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.clock.Now().Sub(s.lastSuccess) > 2*time.Hour {
		return errors.New("no successful hourly maintenance run in the past two hours")
	}
	return nil
}

func (s *Service) integrity(context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.integrityErr
}

// SkipRestored prevents stale outbox rows from being sent after recovery.
func SkipRestored(ctx context.Context, tx *db.Tx, report io.Writer) error {
	hasOutbox, err := db.HasTable(ctx, tx, "notifications_log")
	if err != nil || !hasOutbox {
		return err
	}
	n, err := skipPendingOnRestore(ctx, tx)
	if err != nil {
		return err
	}
	noun := "notifications"
	if n == 1 {
		noun = "notification"
	}
	_, err = fmt.Fprintf(report, "%d pending %s skipped\n", n, noun)
	return err
}
