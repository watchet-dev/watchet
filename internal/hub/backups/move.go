package backups

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

const moveRunLimit = 10 * time.Minute

// errDamagedFile is a file whose content on the hub disk no longer matches its name: another copy cannot verify.
var errDamagedFile = errors.New("damaged on the hub disk")

// moveProgress is the move of the hub disk to the hub bucket, kept in memory (S14-MOV-6).
type moveProgress struct {
	mu      sync.Mutex
	current *MoveCurrent
	// verified holds the files of each repository read back by fileKey: true for a good copy, false for a file already
	// damaged on the disk.
	verified map[string]map[uint64]bool
	// refused holds the repositories that the hub looks at again only after a while: too large to move, or with files
	// on the disk that have not moved.
	refused map[string]refusedMove
	err     string
	errMS   int64
}

type refusedMove struct {
	err error
	at  time.Time
}

const refusedMovePause = time.Hour

// refusal is the error that a repository was refused with within the last hour.
func (m *moveProgress) refusal(repo string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	last := m.refused[repo]
	if now.Sub(last.at) >= refusedMovePause {
		return nil
	}
	return last.err
}

func (m *moveProgress) refuse(repo string, err error, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.refused == nil {
		m.refused = map[string]refusedMove{}
	}
	m.refused[repo] = refusedMove{err, now}
}

// MoveCurrent is the repository being moved.
type MoveCurrent struct {
	RepoID        string `json:"repo_id"`
	WorkspaceSlug string `json:"workspace_slug"`
	ServerName    string `json:"server_name"`
	Phase         string `json:"phase"`
	FilesDone     int    `json:"files_done"`
	FilesTotal    int    `json:"files_total"`
	BytesDone     int64  `json:"bytes_done"`
	BytesTotal    int64  `json:"bytes_total"`
}

// MoveStatus is the move on the admin storage route (S14-API-6).
type MoveStatus struct {
	ReposLeft int          `json:"repos_left"`
	Current   *MoveCurrent `json:"current"`
	Error     string       `json:"error"`
	ErrorMS   *int64       `json:"error_ms"`
}

// MoveStatus is nil when no hub repository is left on the disk.
func (s *Storage) MoveStatus(ctx context.Context) (*MoveStatus, error) {
	if s.hub == nil {
		return nil, nil
	}
	left, err := countReposToMove(ctx, s.db.Reader())
	if err != nil || left == 0 {
		return nil, err
	}
	s.move.mu.Lock()
	defer s.move.mu.Unlock()
	out := &MoveStatus{ReposLeft: left, Error: s.move.err}
	if s.move.current != nil {
		current := *s.move.current
		out.Current = &current
	}
	if s.move.errMS != 0 {
		at := s.move.errMS
		out.ErrorMS = &at
	}
	return out, nil
}

func (m *moveProgress) set(update func(*MoveCurrent)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != nil {
		update(m.current)
	}
}

func (m *moveProgress) fail(err error, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err, m.errMS = err.Error(), at.UnixMilli()
}

// moveRepositories moves hub repositories from the disk to the hub bucket, one at a time (S14-MOV-1).
func (s *Service) moveRepositories(ctx context.Context) error {
	if s.hub == nil || !s.hub.current().ok || s.hub.current().unversioned {
		return nil
	}
	ctx, cancel := clock.WithTimeout(ctx, s.clock, moveRunLimit)
	defer cancel()
	leftover := s.removeMoved(ctx)
	repos, err := reposToMove(ctx, s.db.Reader())
	if err != nil {
		return errors.Join(leftover, err)
	}
	// The job returns what failed, so that its admins hear of a move that fails at every run (S14-MOV-7).
	failed := func(name string, err error) {
		if ctx.Err() != nil {
			return
		}
		err = fmt.Errorf("%s: %w", name, err)
		s.move.fail(err, s.clock.Now())
		if !errors.Is(err, errTooManyFiles) { // it stays on the disk and is maintained there
			leftover = errors.Join(leftover, err)
		}
	}
	for _, record := range repos {
		repo := record.repo
		if err := s.movable(ctx, record); err != nil {
			failed(repo.name, err)
			continue
		}
		if !repo.place.moving {
			started, err := s.startMove(ctx, repo.id)
			if err != nil || !started {
				if err != nil {
					failed(repo.name, err)
				}
				continue
			}
			now := s.clock.Now().UnixMilli()
			repo.place.moving, repo.place.moveStartedMS = true, &now
		}
		finished, err := s.moveRepository(ctx, repo)
		if err != nil {
			failed(repo.name, err)
			if errors.Is(err, syscall.EIO) {
				// The fault is in this repository's files: it must not hold up the others.
				continue
			}
			return leftover
		}
		if !finished {
			// One repository at a time: the next run goes on with this one.
			return leftover
		}
	}
	return leftover
}

// movable refuses a repository that must stay where it is. One whose directory is not there, as with a volume that is not
// mounted, would end its move with nothing in the bucket; one with too many files would take no maintenance while its
// move cannot end (S14-MOV-1).
func (s *Service) movable(ctx context.Context, record policyRecord) error {
	repo, now := record.repo, s.clock.Now()
	if err := s.move.refusal(repo.id, now); err != nil {
		return err
	}
	disk := diskObjects{base: s.base, server: repo.server}
	if record.initialized {
		config := objectRef{name: "config"}
		_, err := disk.stat(ctx, config)
		if notExist(err) {
			bucket, bucketErr := s.hubObjects(repo)
			if bucketErr != nil {
				return bucketErr
			}
			_, err = bucket.stat(ctx, config)
		}
		if notExist(err) {
			return errRepositoryMissing
		}
		if err != nil {
			return err
		}
	}
	if repo.place.moving {
		return s.stillOnDisk(ctx, repo, disk)
	}
	files := 0
	err := disk.liveFiles(ctx, func(objectRef, int64) error {
		if files++; files > maxMovedFiles {
			return errTooManyFiles
		}
		return nil
	})
	if errors.Is(err, errTooManyFiles) {
		s.move.refuse(repo.id, err, now)
	}
	return err
}

// moveClockSkew is how far the clock of the bucket may be behind the one of the hub.
const moveClockSkew = 5 * time.Minute

// stillOnDisk refuses to go on with a move whose source is gone, as after a restart without the volume: the bucket has
// only what was copied until then (S14-MOV-1). The move deletes nothing before the switch, so a config it copied must
// still be on the disk. One that the bucket got in another way, from a new repository or an earlier move, need not be.
func (s *Service) stillOnDisk(ctx context.Context, repo policyRepo, disk diskObjects) error {
	config := objectRef{name: "config"}
	if _, err := disk.stat(ctx, config); !notExist(err) {
		return err
	}
	bucket, err := s.hubObjects(repo)
	if err != nil {
		return err
	}
	copied, err := bucket.stat(ctx, config)
	if notExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	began := time.UnixMilli(*repo.place.moveStartedMS)
	if copied.received.Before(began) && copied.written.After(began.Add(-moveClockSkew)) {
		return errRepositoryMissing
	}
	return nil
}

// removeMoved removes the disk directories that moved repositories left behind when the hub stopped or the removal
// failed after the switch (S14-MOV-5).
func (s *Service) removeMoved(ctx context.Context) error {
	moved, err := movedRepos(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	var result error
	for _, record := range moved {
		disk := diskObjects{base: s.base, server: record.repo.server}
		if _, err := os.Lstat(filepath.Join(s.base, disk.liveDir())); notExist(err) {
			continue
		}
		if err := s.removeMovedDirectory(ctx, record.repo, disk); err != nil {
			result = errors.Join(result, fmt.Errorf("remove the moved repository of %s from the disk: %w", record.repo.name, err))
		}
	}
	return result
}

func (s *Service) removeMovedDirectory(ctx context.Context, repo policyRepo, disk diskObjects) error {
	if err := s.move.refusal(repo.id, s.clock.Now()); err != nil {
		return err
	}
	bucket, err := s.hubObjects(repo)
	if err != nil {
		return err
	}
	current, err := bucket.currentFiles(ctx)
	if err != nil {
		return err
	}
	st := s.policy.track(repo)
	if err := st.files.LockContext(ctx); err != nil {
		return err
	}
	defer st.files.Unlock()
	held := func(ref objectRef, size int64) bool { return ref.kind == "locks" || current.has(fileKey(ref, size)) }
	err = disk.removeMoved(ctx, held)
	if errors.Is(err, errNotInBucket) {
		// Maintenance of the bucket deletes files too: what it ever held has moved.
		if current, err = bucket.everHeld(ctx); err == nil {
			err = disk.removeMoved(ctx, held)
		}
	}
	if err != nil && ctx.Err() == nil {
		s.move.refuse(repo.id, err, s.clock.Now())
	}
	return err
}

// startMove marks a repository as moving unless maintenance is open or pending on it.
func (s *Service) startMove(ctx context.Context, id string) (bool, error) {
	started := false
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		target, err := moveTarget(ctx, tx, id)
		if err != nil {
			return err
		}
		if blocked, err := s.maintenanceActive(ctx, tx, target); err != nil || blocked {
			return err
		}
		started, err = beginMove(ctx, tx, id, tx.Now().UnixMilli())
		return err
	})
	return started, err
}

// moveRepository runs one step of a repository's move and reports whether the move finished.
func (s *Service) moveRepository(ctx context.Context, repo policyRepo) (bool, error) {
	disk := diskObjects{base: s.base, server: repo.server}
	bucket, err := s.hubObjects(repo)
	if err != nil {
		return false, err
	}
	var files int
	var total int64
	if err := disk.liveFiles(ctx, func(_ objectRef, size int64) error {
		files++
		total += size
		return nil
	}); err != nil {
		return false, err
	}
	state, err := moveState(ctx, s.db.Reader(), repo.id)
	if err != nil {
		return false, err
	}
	s.move.mu.Lock()
	s.move.current = &MoveCurrent{
		RepoID: repo.id, WorkspaceSlug: repo.slug, ServerName: repo.name, Phase: state,
		FilesTotal: files, BytesTotal: total,
	}
	s.move.mu.Unlock()
	root, err := disk.root()
	if err != nil {
		return false, err
	}
	defer root.Close()
	if state == "copying" {
		if err := s.copyFiles(ctx, repo, root, disk, bucket); err != nil {
			return false, err
		}
		if err := s.db.Write(ctx, func(tx *db.Tx) error { return setMoveState(ctx, tx, repo.id, "verifying") }); err != nil {
			return false, err
		}
		s.move.set(func(c *MoveCurrent) { c.Phase, c.FilesDone, c.BytesDone = "verifying", 0, 0 })
	}
	done, err := s.verifyFiles(ctx, repo, root, disk, bucket)
	if err != nil || !done {
		return false, err
	}
	return s.finishMove(ctx, repo, disk)
}

// copyFiles puts every disk file missing in the bucket or there with another size (S14-MOV-3).
func (s *Service) copyFiles(ctx context.Context, repo policyRepo, root *os.Root, disk diskObjects, bucket *bucketObjects) error {
	current, err := bucket.currentFiles(ctx)
	if err != nil {
		return err
	}
	return disk.liveFiles(ctx, func(ref objectRef, size int64) error {
		if !current.has(fileKey(ref, size)) {
			if err := s.putMoved(ctx, repo, root, disk, bucket, ref); err != nil {
				return err
			}
		}
		s.move.set(func(c *MoveCurrent) { c.FilesDone++; c.BytesDone += size })
		return nil
	})
}

// putMoved copies one disk file into the bucket; one deleted meanwhile is left out. A lock goes under the repository
// lock, as its delete does: restic's delete would otherwise be undone by a copy in flight.
func (s *Service) putMoved(ctx context.Context, repo policyRepo, root *os.Root, disk diskObjects, bucket *bucketObjects, ref objectRef) error {
	if ref.kind == "locks" {
		st := s.policy.track(repo)
		if err := st.files.LockContext(ctx); err != nil {
			return err
		}
		defer st.files.Unlock()
	}
	if err := bucket.putLocal(ctx, root, ref, disk.livePath(ref)); err != nil && !notExist(err) {
		return err
	}
	return nil
}

// verifyFiles reads every disk file back from the bucket; a mismatch is put again and checked at the next run, unless
// the disk file itself is damaged: another copy cannot verify, so it moves as it is and is noted as not good (S14-MOV-4).
func (s *Service) verifyFiles(ctx context.Context, repo policyRepo, root *os.Root, disk diskObjects, bucket *bucketObjects) (bool, error) {
	id := repo.id
	s.move.mu.Lock()
	if s.move.verified == nil {
		s.move.verified = map[string]map[uint64]bool{}
	}
	verified := s.move.verified[id]
	if verified == nil {
		verified = map[uint64]bool{}
		s.move.verified[id] = verified
	}
	s.move.mu.Unlock()
	done := true
	err := disk.liveFiles(ctx, func(ref objectRef, size int64) error {
		key := fileKey(ref, size)
		if _, known := verified[key]; !known {
			ok, err := s.verifyFile(ctx, root, bucket, ref, size, disk.livePath(ref))
			if notExist(err) {
				return nil
			}
			damaged := errors.Is(err, errDamagedFile)
			if err != nil && !damaged {
				return err
			}
			if !ok && !damaged {
				done = false
				return s.putMoved(ctx, repo, root, disk, bucket, ref)
			}
			s.move.mu.Lock()
			verified[key] = !damaged
			s.move.mu.Unlock()
		}
		s.move.set(func(c *MoveCurrent) { c.FilesDone++; c.BytesDone += size })
		return nil
	})
	return done && err == nil, err
}

func (s *Service) verifyFile(ctx context.Context, root *os.Root, bucket *bucketObjects, ref objectRef, wantSize int64, path string) (bool, error) {
	if _, err := root.Lstat(path); err != nil {
		return false, err
	}
	want, err := hex.DecodeString(ref.name)
	if ref.kind == "" || err != nil {
		if want, err = hashFile(root, path); err != nil {
			return false, err
		}
	}
	got, size, err := bucket.hashObject(ctx, ref)
	if notExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if size == wantSize && bytes.Equal(got, want) {
		return true, nil
	}
	local, err := hashFile(root, path)
	if err != nil {
		return false, err
	}
	if bytes.Equal(got, local) {
		return false, errDamagedFile
	}
	return false, nil
}

func hashFile(root *os.Root, path string) ([]byte, error) {
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	digest := sha256.New()
	if _, err := io.CopyBuffer(digest, f, make([]byte, copyBufferBytes)); err != nil {
		return nil, err
	}
	return digest.Sum(nil), nil
}

// finishMove switches the repository to the bucket in one write, then removes its disk directory (S14-MOV-5).
func (s *Service) finishMove(ctx context.Context, repo policyRepo, disk diskObjects) (bool, error) {
	st := s.policy.track(repo)
	if err := st.files.LockContext(ctx); err != nil {
		return false, err
	}
	defer st.files.Unlock()
	// An upload routed to the disk before the move began can land after the run listed the disk; the repository
	// lock keeps out any other until the switch, and the next run copies what this one missed.
	s.move.mu.Lock()
	verified := s.move.verified[repo.id]
	s.move.mu.Unlock()
	late := false
	var damaged []string
	if err := disk.liveFiles(ctx, func(ref objectRef, size int64) error {
		good, known := verified[fileKey(ref, size)]
		late = late || !known
		if known && !good {
			damaged = append(damaged, ref.path())
		}
		return nil
	}); err != nil || late {
		return false, err
	}
	if err := s.stillOnDisk(ctx, repo, disk); err != nil {
		return false, err
	}
	slices.Sort(damaged)
	if err := s.db.Write(ctx, func(tx *db.Tx) error {
		if err := endMove(ctx, tx, repo.id, tx.Now().UnixMilli()); err != nil || len(damaged) == 0 {
			return err
		}
		reason := fmt.Sprintf("%d files on the hub's disk were damaged before the move to the hub bucket, the first is %s", len(damaged), damaged[0])
		return s.policy.alerts.Notify(ctx, tx, repoAlert(repo, "backup_files_damaged", reason, tx.Now()))
	}); err != nil {
		return false, err
	}
	s.move.mu.Lock()
	delete(s.move.verified, repo.id)
	s.move.current, s.move.err, s.move.errMS = nil, "", 0
	s.move.mu.Unlock()
	if err := disk.removeMoved(ctx, func(ref objectRef, size int64) bool {
		_, known := verified[fileKey(ref, size)]
		return known
	}); err != nil {
		// The repository has moved: the next runs try the removal again (removeMoved).
		slog.WarnContext(ctx, "moved backup repository stays on the disk", "repo_id", repo.id, "error", err)
	}
	record, err := policyRecordByID(ctx, s.db.Reader(), repo.id)
	if err != nil {
		return true, err
	}
	s.policy.track(record.repo)
	return true, s.policy.measureRepository(ctx, st, record)
}
