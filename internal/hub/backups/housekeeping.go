package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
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
	// ownBucketLimit bounds what one repository in a workspace's bucket may take of a reconcile: that storage is not
	// the hub's, and may never answer.
	ownBucketLimit = 5 * time.Minute
	// hubRepoLimit does the same for hub storage, where one repository of very many files must not take the run from
	// the others.
	hubRepoLimit = 15 * time.Minute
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
		OwnAlert: true, // a workspace's own storage may refuse for days, which its backups report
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
	var servers []policyRecord
	for _, record := range repos {
		if record.repo.place.ownBucket() {
			if record.repo.place.sftp {
				servers = append(servers, record)
			}
			continue
		}
		limited, cancel := context.WithTimeout(ctx, hubRepoLimit)
		err := s.policy.pruneTrash(limited, record.repo, now, trashDays)
		cancel()
		if err != nil {
			result = errors.Join(result, fmt.Errorf("prune the trash of backup repository %s: %w", record.repo.id, err))
		}
	}
	s.pruneServers(ctx, servers, now, trashDays)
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
	if err := st.files.LockContext(ctx); err != nil {
		return err
	}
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
	repos, err := s.policy.knownRepos(ctx)
	if err != nil {
		return err
	}
	err = reconcileInTurn(ctx, repos, ownBucketLimit, s.reconcileRepository)
	return errors.Join(err, s.checkTargetSpace(ctx), s.policy.flush(ctx))
}

type reconcileFunc func(context.Context, policyRecord) error

// reconcileInTurn reconciles the hub's repositories, then those in workspace buckets. A bucket that let one of its
// repositories run out of time is left alone until the next run.
func reconcileInTurn(ctx context.Context, repos []policyRecord, limit time.Duration, reconcile reconcileFunc) error {
	var result error
	late := map[string]bool{}
	for _, own := range []bool{false, true} {
		for _, record := range repos {
			place := record.repo.place
			if place.ownBucket() != own || record.repo.forgotten() || late[place.target] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return errors.Join(result, err)
			}
			err := reconcileWithin(ctx, record, limit, reconcile)
			if err == nil {
				continue
			}
			var slow net.Error
			late[place.target] = own && errors.As(err, &slow) && slow.Timeout()
			result = errors.Join(result, fmt.Errorf("reconcile backup repository %s: %w", record.repo.id, err))
		}
	}
	return result
}

// reconcileWithin gives a repository limited time: limit in a workspace's bucket, hubRepoLimit in hub storage.
func reconcileWithin(ctx context.Context, record policyRecord, limit time.Duration, reconcile reconcileFunc) error {
	if !record.repo.place.ownBucket() {
		limit = hubRepoLimit
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return reconcile(ctx, record)
}

func (s *Service) reconcileRepository(ctx context.Context, record policyRecord) error {
	st := s.policy.track(record.repo)
	if err := st.files.LockContext(ctx); err != nil {
		return err
	}
	defer st.files.Unlock()
	// A move or a storage change may have ended since the caller read the record.
	record, err := policyRecordByID(ctx, s.db.Reader(), record.repo.id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.policy.track(record.repo)
	objects, err := s.objects(ctx, record.repo)
	if err != nil {
		return err
	}
	found, err := s.checkRepository(ctx, record, objects)
	if err != nil {
		return err
	}
	if !found && record.serverDeleted {
		return nil // its files may be gone on purpose: the records stay until "repo purge"
	}
	if !found {
		return errRepositoryMissing
	}
	if err := s.refreshVersioning(ctx, record.repo, objects); err != nil {
		return err
	}
	if err := s.policy.measureRepository(ctx, st, record, false); err != nil {
		return err
	}
	present := snapshotNames{}
	if err := objects.list(ctx, "snapshots", false, func(name string, _ int64) error { return present.add(name) }); err != nil {
		return err
	}
	if err := s.reconcilePresence(ctx, record.repo, present); err != nil {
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

// checkRepository tells whether an initialized repository is in its storage. One that answers without it, such as a
// server whose disk is not mounted, would look empty, and the hub would forget its dumps after the trash days
// (S5-HK-5). The hub disk needs no check: it holds the database too.
func (s *Service) checkRepository(ctx context.Context, record policyRecord, objects repoObjects) (found bool, err error) {
	found = true
	if record.initialized && !record.purging && !record.repo.place.onDisk() {
		_, err := objects.stat(ctx, objectRef{name: "config"})
		if err != nil && !notExist(err) {
			return false, err
		}
		found = err == nil
	}
	// Nothing would close the incident of an archived repository: the old one of a storage change only fails the job.
	missing := !found && !record.archived
	s.repositoryFound(record.repo, !missing)
	return found, s.tellMissing(ctx, record.repo, missing)
}

// tellMissing opens the incident of a repository that is not in its storage, and closes it once it is.
func (s *Service) tellMissing(ctx context.Context, repo policyRepo, missing bool) error {
	open, err := alerting.OpenDetails(ctx, s.db.Reader(), repo.workspace, "backup_repo", repo.id)
	if err != nil {
		return err
	}
	told := slices.ContainsFunc(open, func(item alerting.OpenDetail) bool { return item.Kind == repositoryMissingAlert })
	if told == missing {
		return nil
	}
	return s.db.WriteLow(ctx, func(tx *db.Tx) error {
		if missing {
			// The repository may have been archived while its storage was asked.
			if now, err := policyRecordByID(ctx, tx, repo.id); err != nil || now.archived {
				if errors.Is(err, db.ErrNotFound) {
					err = nil
				}
				return err
			}
			return s.policy.alerts.Open(ctx, tx, repoAlert(repo, repositoryMissingAlert, "the storage answers without the repository", tx.Now()))
		}
		return s.policy.alerts.Resolve(ctx, tx, repoAlert(repo, repositoryMissingAlert, "the repository is in its storage", tx.Now()))
	})
}

func (s *Service) reconcilePresence(ctx context.Context, repo policyRepo, files snapshotNames) error {
	after := ""
	for {
		rows, err := snapshotPresenceChunk(ctx, s.db.Reader(), repo.id, after)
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
				if err := s.reportLost(ctx, tx, repo, edits); err != nil {
					return err
				}
				return updateSnapshotPresence(ctx, tx, repo.id, edits)
			}); err != nil {
				return err
			}
		}
		if len(rows) < housekeepingChunk {
			return nil
		}
	}
}

// reportLost tells the workspace about snapshots that vanished inside the minimum retention age: no delete through the
// hub removes those, so something else did (S5-HK-6). Each is told once, when it turns absent.
func (s *Service) reportLost(ctx context.Context, tx *db.Tx, repo policyRepo, edits []snapshotPresence) error {
	now := tx.Now()
	lost, err := lostSnapshots(ctx, tx, repo.id, edits, now.AddDate(0, 0, -s.policy.config.MinKeepDays).UnixMilli())
	if err != nil || lost == 0 {
		return err
	}
	reason := fmt.Sprintf("Backups younger than the minimum retention age are missing from the storage: %d", lost)
	return s.policy.alerts.Notify(ctx, tx, repoAlert(repo, "backup_unexpected_delete", reason, now))
}
