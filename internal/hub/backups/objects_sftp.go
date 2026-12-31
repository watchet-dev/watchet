package backups

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/sftp"
)

const (
	kindSFTP = "sftp"
	// sftpTrash holds the trash of every repository under a target's path (S19-STO-1).
	sftpTrash = "watchet-trash"
	// sftpParallel is how many folders are listed, or files deleted, at a time (S19-STO-3).
	sftpParallel = 16
	// sftpCleanup bounds removing what a failed step left; its request may already be over.
	sftpCleanup = 20 * time.Second
	// tmpLifetime is how old an interrupted upload is before it is removed (S19-STO-2).
	tmpLifetime = 24 * time.Hour
)

// sftpObjects is a repository under <path>/<location>/ on a workspace's SFTP server (S19-STO-1).
type sftpObjects struct {
	connect        func(ctx context.Context) (*sftp.Client, error)
	base, location string
	spoolDir       string
	now            func() time.Time
	// note keeps how a request of the storage ended (S19-TGT-9).
	note func(op string, err error)
}

// errSFTP marks a failed request to an SFTP server (S19-STO-8).
type errSFTP struct {
	op  string
	err error
}

func (e *errSFTP) Error() string { return "backup server " + e.op + ": " + e.err.Error() }
func (e *errSFTP) Unwrap() error { return e.err }

// opRepository is the look for the config of an initialized repository.
const opRepository = "repository"

// outlives reports whether the failure of a request stays the storage's last one after another request worked: on a
// full disk or in a read-only folder restic still reads, and removes its lock, and a server without the repository
// answers everything.
func outlives(failed, worked string) bool {
	switch failed {
	case "write", "delete", "create", "restore":
		return worked != failed && worked != "write"
	case opRepository:
		return worked != opRepository
	}
	return false
}

// result notes how a request ended and marks its failure.
func (o *sftpObjects) result(op string, err error) error {
	var known *errSFTP
	switch {
	case err == nil || notExist(err):
		o.note(op, nil)
	case errors.Is(err, context.Canceled) || errors.As(err, &known):
	default:
		o.note(op, err)
		return &errSFTP{op: op, err: err}
	}
	return err
}

func (o *sftpObjects) live(rel string) string { return path.Join(o.base, o.location, rel) }

func (o *sftpObjects) trashed(day, kind, name string) string {
	return path.Join(o.base, sftpTrash, o.location, day, kind, name)
}

func fileInfo(info sftp.Info) objectInfo { return objectInfo{size: info.Size, received: info.Modified} }

// mkdirAll creates a folder and the ones above it. A server may answer an existing folder with any failure.
func mkdirAll(ctx context.Context, c *sftp.Client, dir string) error {
	err := c.Mkdir(ctx, dir)
	if notExist(err) && path.Dir(dir) != dir && path.Dir(dir) != "." {
		if err := mkdirAll(ctx, c, path.Dir(dir)); err != nil {
			return err
		}
		err = c.Mkdir(ctx, dir)
	}
	if err == nil {
		return nil
	}
	if info, statErr := c.Stat(ctx, dir); statErr == nil && info.Dir() {
		return nil
	}
	return err
}

// inFolder runs an operation that creates name, and again once the folder of name exists.
func inFolder(ctx context.Context, c *sftp.Client, name string, create func() error) error {
	err := create()
	if !notExist(err) {
		return err
	}
	if err := mkdirAll(ctx, c, path.Dir(name)); err != nil {
		return err
	}
	return create()
}

func (o *sftpObjects) create(ctx context.Context) error {
	c, err := o.connect(ctx)
	if err == nil {
		for _, kind := range objectDirectories {
			if err = mkdirAll(ctx, c, o.live(kind)); err != nil {
				break
			}
		}
	}
	return o.result("create", err)
}

func (o *sftpObjects) stat(ctx context.Context, ref objectRef) (objectInfo, error) {
	c, err := o.connect(ctx)
	if err != nil {
		return objectInfo{}, o.result("stat", err)
	}
	info, err := c.Stat(ctx, o.live(ref.path()))
	if err != nil {
		return objectInfo{}, o.result("stat", err)
	}
	if !info.Regular() {
		return objectInfo{}, errNotRegular
	}
	return fileInfo(info), o.result("stat", nil)
}

func (o *sftpObjects) open(ctx context.Context, ref objectRef, end func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	return o.openPath(ctx, o.live(ref.path()), end)
}

func (o *sftpObjects) openPath(ctx context.Context, name string, end func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	c, err := o.connect(ctx)
	if err != nil {
		return nil, objectInfo{}, o.result("read", err)
	}
	file, err := c.Open(ctx, name, end)
	if err != nil {
		return nil, objectInfo{}, o.result("read", err)
	}
	return file, fileInfo(file.Info()), o.result("read", nil)
}

func (o *sftpObjects) list(ctx context.Context, kind string, _ bool, visit func(string, int64) error) error {
	return o.walk(ctx, kind, func(ref objectRef, info objectInfo) error { return visit(ref.name, info.size) })
}

// walk visits the files of one kind, one at a time. An error of visit is returned as it is.
func (o *sftpObjects) walk(ctx context.Context, kind string, visit func(objectRef, objectInfo) error) error {
	c, err := o.connect(ctx)
	if err != nil {
		return o.result("list", err)
	}
	folders := []string{""}
	if kind == "data" {
		folders = folders[:0]
		if err := readFolder(ctx, c, o.live(kind), func(name string, info sftp.Info) error {
			if hexName(name, 2) && info.Dir() {
				folders = append(folders, name)
			}
			return nil
		}); err != nil {
			return o.result("list", err)
		}
	}
	return o.visitFolders(ctx, c, folders, func(folder string) string { return o.live(path.Join(kind, folder)) },
		func(folder, name string, info objectInfo) error {
			if !hexName(name, 64) || folder != "" && name[:2] != folder {
				return nil
			}
			return visit(objectRef{kind, name}, info)
		})
}

// visitFolders lists folders in parallel and visits their regular files one at a time.
func (o *sftpObjects) visitFolders(ctx context.Context, c *sftp.Client, folders []string, place func(string) string, visit func(folder, name string, info objectInfo) error) error {
	var mu sync.Mutex
	var stopped error
	err := inParallel(ctx, folders, func(ctx context.Context, folder string) error {
		return readFolder(ctx, c, place(folder), func(name string, info sftp.Info) error {
			if !info.Regular() {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			if stopped == nil {
				stopped = visit(folder, name, fileInfo(info))
			}
			return stopped
		})
	})
	if stopped != nil {
		return stopped
	}
	return o.result("list", err)
}

// readFolder lists a folder; one that is not there is empty.
func readFolder(ctx context.Context, c *sftp.Client, name string, visit func(string, sftp.Info) error) error {
	err := c.ReadDir(ctx, name, visit)
	if notExist(err) {
		return nil
	}
	return err
}

// inParallel runs do for every item, sftpParallel at a time, and returns the first error.
func inParallel[T any](ctx context.Context, items []T, do func(context.Context, T) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	work := make(chan T)
	var wait sync.WaitGroup
	for range min(sftpParallel, len(items)) {
		wait.Go(func() {
			for item := range work {
				if ctx.Err() != nil {
					continue
				}
				if err := do(ctx, item); err != nil {
					cancel(err)
				}
			}
		})
	}
	for _, item := range items {
		work <- item
	}
	close(work)
	wait.Wait()
	return context.Cause(ctx)
}

func (o *sftpObjects) spool(context.Context) (*spoolFile, error) { return newSpool(o.spoolDir) }
func (*sftpObjects) release(file *spoolFile) error               { return releaseSpool(file) }
func (*sftpObjects) atomic() bool                                { return false }

// put uploads into .tmp and renames, so a name that exists is always a whole file (S19-STO-2).
func (o *sftpObjects) put(ctx context.Context, ref objectRef, file *spoolFile, at time.Time) error {
	c, err := o.connect(ctx)
	if err != nil {
		return o.result("write", err)
	}
	tmp := o.live(".tmp/" + rand.Text())
	name := o.live(ref.path())
	err = inFolder(ctx, c, tmp, func() error {
		if _, err := file.file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		return c.WriteFile(ctx, tmp, file.file, file.size, at)
	})
	if err == nil {
		err = inFolder(ctx, c, name, func() error { return c.Rename(ctx, tmp, name) })
		if err == nil {
			return o.result("write", nil)
		}
		if _, statErr := c.Stat(ctx, name); statErr == nil {
			err = os.ErrExist
		}
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		err = fullOr(ctx, c, o.base, err, file.size)
	}
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), sftpCleanup)
	defer cancel()
	_ = c.Remove(clean, tmp)
	switch {
	case errors.Is(err, os.ErrExist):
		return os.ErrExist
	case notExist(err):
		// The folder was just made: a server that still misses it is failing, the caller's file is not.
		err = errRepositoryMissing
	}
	return o.result("write", err)
}

// fullOr names a full disk, which SFTP version 3 reports as a plain failure (S19-STO-8).
func fullOr(ctx context.Context, c *sftp.Client, base string, err error, size int64) error {
	var status *sftp.StatusError
	if !errors.As(err, &status) {
		return err
	}
	if space, spaceErr := c.Space(ctx, folderOf(base)); spaceErr == nil && space.Free < size {
		return sftp.ErrFull
	}
	return err
}

// folderOf is a target's path for the server: the login folder when it is empty.
func folderOf(base string) string {
	if base == "" {
		return "."
	}
	return base
}

func (o *sftpObjects) removeLock(ctx context.Context, ref objectRef) (freed, trashed int64, err error) {
	info, err := o.stat(ctx, ref)
	if err != nil {
		return 0, 0, err
	}
	c, err := o.connect(ctx)
	if err == nil {
		err = c.Remove(ctx, o.live(ref.path()))
	}
	return info.size, 0, o.result("delete", err)
}

func (o *sftpObjects) trash(ctx context.Context, ref objectRef, info objectInfo, now time.Time) (int64, error) {
	c, err := o.connect(ctx)
	if err != nil {
		return 0, o.result("delete", err)
	}
	from, to := o.live(ref.path()), o.trashed(trashDayOf(now), ref.kind, ref.name)
	err = inFolder(ctx, c, to, func() error { return c.Rename(ctx, from, to) })
	if err == nil {
		return info.size, o.result("delete", nil)
	}
	if notExist(err) {
		return 0, nil
	}
	if there, statErr := c.Stat(ctx, to); statErr == nil && there.Size == info.size {
		// The same file went to the trash earlier today: its name is the hash of its content.
		return 0, o.result("delete", c.Remove(ctx, from))
	}
	return 0, o.result("delete", err)
}

func (o *sftpObjects) measure(ctx context.Context, landing map[string]bool) (used, trash int64, err error) {
	config, err := o.stat(ctx, objectRef{name: "config"})
	if err != nil && !notExist(err) {
		return 0, 0, err
	}
	used = config.size
	for _, kind := range objectDirectories {
		if err := o.walk(ctx, kind, func(ref objectRef, info objectInfo) error {
			if !landing[ref.path()] {
				used += info.size
			}
			return nil
		}); err != nil {
			return 0, 0, err
		}
	}
	err = o.walkTrash(ctx, "", func(_ string, _ objectRef, info objectInfo) error {
		trash += info.size
		return nil
	})
	return used, trash, err
}

func (*sftpObjects) purge(context.Context) error { return nil }
