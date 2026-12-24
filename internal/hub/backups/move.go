package backups

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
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
	// verified holds the files of each repository read back: true for a good copy, false for a file already damaged on
	// the disk.
	verified map[string]map[string]bool
	err      string
	errMS    int64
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
	if s.hub == nil || !s.hub.current().ok {
		return nil
	}
	ctx, cancel := clock.WithTimeout(ctx, s.clock, moveRunLimit)
	defer cancel()
	repos, err := reposToMove(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	for _, record := range repos {
		repo := record.repo
		if !repo.place.moving {
			started, err := s.startMove(ctx, repo.id)
			if err != nil || !started {
				if err != nil {
					s.move.fail(err, s.clock.Now())
				}
				continue
			}
			now := s.clock.Now().UnixMilli()
			repo.place.moving, repo.place.moveStartedMS = true, &now
		}
		finished, err := s.moveRepository(ctx, repo)
		if err != nil {
			if ctx.Err() == nil {
				s.move.fail(fmt.Errorf("%s: %w", repo.name, err), s.clock.Now())
			}
			if errors.Is(err, errDamagedFile) || errors.Is(err, syscall.EIO) {
				// The fault is in this repository's files: it must not hold up the others.
				continue
			}
			return nil
		}
		if !finished {
			// One repository at a time: the next run goes on with this one.
			return nil
		}
	}
	return nil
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

type moveFile struct {
	ref      objectRef
	size     int64
	modified time.Time
}

// moveRepository runs one step of a repository's move and reports whether the move finished.
func (s *Service) moveRepository(ctx context.Context, repo policyRepo) (bool, error) {
	disk := diskObjects{base: s.base, server: repo.server}
	bucket, err := s.hubObjects(repo)
	if err != nil {
		return false, err
	}
	var files []moveFile
	var total int64
	if err := disk.liveFiles(ctx, func(ref objectRef, size int64, modified time.Time) error {
		files = append(files, moveFile{ref, size, modified})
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
		FilesTotal: len(files), BytesTotal: total,
	}
	s.move.mu.Unlock()
	root, err := disk.root()
	if err != nil {
		return false, err
	}
	defer root.Close()
	if state == "copying" {
		if err := s.copyFiles(ctx, root, disk, bucket, files); err != nil {
			return false, err
		}
		if err := s.db.Write(ctx, func(tx *db.Tx) error { return setMoveState(ctx, tx, repo.id, "verifying") }); err != nil {
			return false, err
		}
		s.move.set(func(c *MoveCurrent) { c.Phase, c.FilesDone, c.BytesDone = "verifying", 0, 0 })
	}
	done, err := s.verifyFiles(ctx, root, disk, bucket, repo.id, files)
	if err != nil || !done {
		return false, err
	}
	return s.finishMove(ctx, repo, disk)
}

// copyFiles puts every disk file missing in the bucket or there with another size (S14-MOV-3).
func (s *Service) copyFiles(ctx context.Context, root *os.Root, disk diskObjects, bucket *bucketObjects, files []moveFile) error {
	current, err := bucket.currentFiles(ctx)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if size, ok := current[file.ref.path()]; !ok || size != file.size {
			err := bucket.putLocal(ctx, root, file.ref, disk.livePath(file.ref))
			if err != nil && !notExist(err) {
				return err
			}
		}
		s.move.set(func(c *MoveCurrent) { c.FilesDone++; c.BytesDone += file.size })
	}
	return nil
}

// verifyFiles reads every disk file back from the bucket; a mismatch is put again and checked at the next run, unless
// the disk file itself is damaged (S14-MOV-4).
func (s *Service) verifyFiles(ctx context.Context, root *os.Root, disk diskObjects, bucket *bucketObjects, id string, files []moveFile) (bool, error) {
	s.move.mu.Lock()
	if s.move.verified == nil {
		s.move.verified = map[string]map[string]bool{}
	}
	verified := s.move.verified[id]
	if verified == nil {
		verified = map[string]bool{}
		s.move.verified[id] = verified
	}
	s.move.mu.Unlock()
	done := true
	var damaged []string
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		path := disk.livePath(file.ref)
		good, known := verified[file.ref.path()]
		if known && !good {
			local, err := hashFile(root, path)
			if err != nil || hex.EncodeToString(local) != file.ref.name {
				damaged = append(damaged, file.ref.path())
				continue
			}
			// Someone put a good copy in its place on the disk.
			s.move.mu.Lock()
			delete(verified, file.ref.path())
			s.move.mu.Unlock()
			known = false
		}
		if !known {
			ok, err := s.verifyFile(ctx, root, bucket, file, path)
			if notExist(err) {
				continue
			}
			if errors.Is(err, errDamagedFile) {
				s.move.mu.Lock()
				verified[file.ref.path()] = false
				s.move.mu.Unlock()
				damaged = append(damaged, file.ref.path())
				continue
			}
			if err != nil {
				return false, err
			}
			if !ok {
				done = false
				if err := bucket.putLocal(ctx, root, file.ref, path); err != nil && !notExist(err) {
					return false, err
				}
				continue
			}
			s.move.mu.Lock()
			verified[file.ref.path()] = true
			s.move.mu.Unlock()
		}
		s.move.set(func(c *MoveCurrent) { c.FilesDone++; c.BytesDone += file.size })
	}
	if len(damaged) != 0 {
		return false, fmt.Errorf("%d files, the first is %s: %w", len(damaged), damaged[0], errDamagedFile)
	}
	return done, nil
}

func (s *Service) verifyFile(ctx context.Context, root *os.Root, bucket *bucketObjects, file moveFile, path string) (bool, error) {
	if _, err := root.Lstat(path); err != nil {
		return false, err
	}
	want, err := hex.DecodeString(file.ref.name)
	if file.ref.kind == "" || err != nil {
		if want, err = hashFile(root, path); err != nil {
			return false, err
		}
	}
	got, size, err := bucket.hashObject(ctx, file.ref)
	if notExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if size == file.size && bytes.Equal(got, want) {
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
	if err := disk.liveFiles(ctx, func(ref objectRef, _ int64, _ time.Time) error {
		late = late || !verified[ref.path()]
		return nil
	}); err != nil || late {
		return false, err
	}
	if err := s.db.Write(ctx, func(tx *db.Tx) error { return endMove(ctx, tx, repo.id, tx.Now().UnixMilli()) }); err != nil {
		return false, err
	}
	s.move.mu.Lock()
	delete(s.move.verified, repo.id)
	s.move.current, s.move.err, s.move.errMS = nil, "", 0
	s.move.mu.Unlock()
	if err := disk.removeLive(); err != nil {
		return true, err
	}
	record, err := policyRecordByID(ctx, s.db.Reader(), repo.id)
	if err != nil {
		return true, err
	}
	s.policy.track(record.repo)
	return true, s.policy.measureRepository(ctx, st, record, false)
}
