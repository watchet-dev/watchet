package backups

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

const (
	housekeepingChunk = 5000
	trashDayFormat    = "2006-01-02"
)

// RegisterHousekeeping installs retention and filesystem reconciliation.
func (s *Service) RegisterHousekeeping(tasks *maintenance.Service, runner *jobs.Runner, trashDays int) error {
	if err := tasks.Register(maintenance.Task{Name: "backups", Prune: func(ctx context.Context, now, _ time.Time) error {
		return s.prune(ctx, now.UTC(), trashDays)
	}}); err != nil {
		return err
	}
	return runner.Register(jobs.Job{
		Name: "backups_reconcile", Schedule: jobs.Every(time.Hour), Timeout: 45 * time.Minute, Run: s.reconcile,
	})
}

func (s *Service) prune(ctx context.Context, now time.Time, trashDays int) error {
	cfg, err := settings.Get(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	result := s.pruneRuns(ctx, now, now.AddDate(0, 0, -cfg.RetentionRunsD).UnixMilli())
	for _, task := range []struct {
		query string
		days  int
	}{{pruneReadTokens, 30}, {pruneAbsentSnapshots, trashDays}} {
		cutoff := now.AddDate(0, 0, -task.days).UnixMilli()
		result = errors.Join(result, s.pruneChunks(ctx, task.query, cutoff))
	}
	repos, err := allPolicyRepos(ctx, s.db.Reader())
	if err != nil {
		return errors.Join(result, err)
	}
	for _, record := range repos {
		err := s.policy.pruneTrash(ctx, record.repo, now, trashDays)
		result = errors.Join(result, err)
	}
	return errors.Join(result, s.policy.flush(ctx))
}

// pruneRuns deletes runs older than cutoff, except those the scheduler and the missed detector still read.
func (s *Service) pruneRuns(ctx context.Context, now time.Time, cutoff int64) error {
	keep, err := runsInUseAt(ctx, s.db.Reader(), now)
	if err != nil {
		return err
	}
	after := expiredRun{created: math.MinInt64}
	for {
		var runs []expiredRun
		err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
			var err error
			if runs, err = expiredRuns(ctx, tx, cutoff, after); err != nil {
				return err
			}
			var ids []string
			for _, run := range runs {
				if k, ok := keep[run.job]; !ok || !k.holds(run) {
					ids = append(ids, run.id)
				}
			}
			return deleteRuns(ctx, tx, ids)
		})
		if err != nil || len(runs) < housekeepingChunk {
			return err
		}
		after = runs[len(runs)-1]
	}
}

func (s *Storage) pruneChunks(ctx context.Context, query string, cutoff int64) error {
	for {
		var n int64
		err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
			var err error
			n, err = pruneBackupChunk(ctx, tx, query, cutoff)
			return err
		})
		if err != nil || n < housekeepingChunk {
			return err
		}
	}
}

func (p *storagePolicy) pruneTrash(ctx context.Context, repo policyRepo, now time.Time, days int) error {
	st := p.track(repo)
	st.files.Lock()
	defer st.files.Unlock()
	root, err := os.OpenRoot(p.storage.trash)
	if err != nil {
		return err
	}
	defer root.Close()
	removed := 0
	edited := false
	err = scanDirectory(root, repo.server, func(entry os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() || !expiredTrashDay(entry.Name(), now, days) {
			return nil
		}
		edited = true
		if err := root.RemoveAll(filepath.Join(repo.server, entry.Name())); err != nil {
			return err
		}
		removed++
		return nil
	})
	if removed != 0 {
		slog.InfoContext(ctx, "pruned backup trash", "repo_id", repo.id, "days", removed)
	}
	if edited {
		trash, scanErr := sumStorageFiles(filepath.Join(p.storage.trash, repo.server), false)
		err = errors.Join(err, scanErr)
		if scanErr == nil {
			p.mu.Lock()
			st.trash = trash
			st.change()
			p.mu.Unlock()
		}
	}
	return err
}

func expiredTrashDay(name string, now time.Time, days int) bool {
	day, err := time.Parse(trashDayFormat, name)
	return err == nil && !day.AddDate(0, 0, 1+days).After(now)
}

func (s *Service) reconcile(ctx context.Context) error {
	repos, err := allPolicyRepos(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	var result error
	for _, record := range repos {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		if err := s.reconcileRepository(ctx, record); err != nil {
			result = errors.Join(result, fmt.Errorf("reconcile backup repository %s: %w", record.repo.id, err))
		}
	}
	return errors.Join(result, s.policy.flush(ctx))
}

func (s *Service) reconcileRepository(ctx context.Context, record policyRecord) error {
	st := s.policy.track(record.repo)
	st.files.Lock()
	defer st.files.Unlock()
	if err := s.policy.measureRepository(st, record, false); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := filepath.Join(record.repo.server, "snapshots")
	if err := s.reconcilePresence(ctx, root, record.repo.id, dir); err != nil {
		return err
	}
	var candidates []string
	var unknown int64
	count := func() error {
		if len(candidates) == 0 {
			return nil
		}
		n, err := unknownSnapshotFiles(ctx, s.db.Reader(), record.repo.id, candidates)
		candidates = candidates[:0]
		unknown += n
		return err
	}
	if err := scanDirectory(root, dir, func(entry os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			candidates = append(candidates, entry.Name())
			if len(candidates) == housekeepingChunk {
				return count()
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := count(); err != nil {
		return err
	}
	return s.db.WriteLow(ctx, func(tx *db.Tx) error {
		return setUnknownSnapshots(ctx, tx, record.repo.id, unknown)
	})
}

func (s *Service) reconcilePresence(ctx context.Context, root *os.Root, repo, dir string) error {
	after := ""
	for {
		rows, err := snapshotPresenceChunk(ctx, s.db.Reader(), repo, after)
		if err != nil {
			return err
		}
		edits := rows[:0]
		for _, row := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			after = row.id
			info, err := root.Lstat(filepath.Join(dir, row.id))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			present := err == nil && info.Mode().IsRegular()
			if present != row.present {
				edits = append(edits, snapshotPresence{id: row.id, present: present})
			}
		}
		if len(edits) != 0 {
			if err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
				return updateSnapshotPresence(ctx, tx, repo, edits)
			}); err != nil {
				return err
			}
		}
		if len(rows) < housekeepingChunk {
			return nil
		}
	}
}
