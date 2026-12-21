package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

const (
	housekeepingChunk = 5000
	trashDayFormat    = "2006-01-02"
	// maxSnapshotNames is what a reconcile holds of one repository. Real ones have far fewer snapshots: 100 databases
	// with 2000 kept dumps each come to it.
	maxSnapshotNames = 200_000
)

// snapshotNames are the snapshot files of a repository, by the hash that is their name.
type snapshotNames map[[sha256.Size]byte]struct{}

func snapshotName(name string) (key [sha256.Size]byte, ok bool) {
	if len(name) != 2*len(key) {
		return key, false
	}
	_, err := hex.Decode(key[:], []byte(name))
	return key, err == nil
}

func (n snapshotNames) add(name string) error {
	key, ok := snapshotName(name)
	if !ok {
		return nil
	}
	if _, known := n[key]; !known && len(n) == maxSnapshotNames {
		return fmt.Errorf("more than %d snapshots", maxSnapshotNames)
	}
	n[key] = struct{}{}
	return nil
}

func (n snapshotNames) has(name string) bool {
	key, ok := snapshotName(name)
	if !ok {
		return false
	}
	_, ok = n[key]
	return ok
}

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
		if record.repo.forgotten() {
			continue
		}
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
	objects, err := p.storage.objects(ctx, repo)
	if err != nil {
		return err
	}
	trash, changed, err := objects.pruneTrash(ctx, now, days)
	if changed {
		p.mu.Lock()
		st.trash = trash
		st.change()
		p.mu.Unlock()
	}
	return err
}

// forgotten reports a repository in the own bucket of a purged workspace: the hub dropped its keys (S14-TGT-8).
func (r policyRepo) forgotten() bool {
	return r.purged && r.place.ownBucket()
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
		if record.repo.forgotten() {
			continue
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
	if err := s.policy.measureRepository(ctx, st, record, false); err != nil {
		return err
	}
	objects, err := s.objects(ctx, record.repo)
	if err != nil {
		return err
	}
	present := snapshotNames{}
	if err := objects.list(ctx, "snapshots", false, func(name string, _ int64) error { return present.add(name) }); err != nil {
		return err
	}
	if err := s.reconcilePresence(ctx, record.repo.id, present); err != nil {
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
	for name := range present {
		if err := ctx.Err(); err != nil {
			return err
		}
		candidates = append(candidates, hex.EncodeToString(name[:]))
		if len(candidates) == housekeepingChunk {
			if err := count(); err != nil {
				return err
			}
		}
	}
	if err := count(); err != nil {
		return err
	}
	return s.db.WriteLow(ctx, func(tx *db.Tx) error {
		return setUnknownSnapshots(ctx, tx, record.repo.id, unknown)
	})
}

func (s *Service) reconcilePresence(ctx context.Context, repo string, files snapshotNames) error {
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
			if present := files.has(row.id); present != row.present {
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
