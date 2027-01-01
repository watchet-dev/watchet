package backups

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// diskObjects is a repository on the hub disk: restic/<server> and its trash restic-trash/<server>/<day>/<kind>.
type diskObjects struct {
	base   string // the hub data directory
	server string
}

func (d diskObjects) liveDir() string  { return filepath.Join("restic", d.server) }
func (d diskObjects) trashDir() string { return filepath.Join("restic-trash", d.server) }

func (d diskObjects) livePath(ref objectRef) string {
	return filepath.Join(d.liveDir(), filepath.FromSlash(ref.path()))
}

func (d diskObjects) root() (*os.Root, error) { return os.OpenRoot(d.base) }

func (d diskObjects) create(context.Context) error {
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	for _, kind := range append([]string{".tmp"}, objectDirectories...) {
		if err := root.MkdirAll(filepath.Join(d.liveDir(), kind), 0o700); err != nil {
			return err
		}
	}
	for i := range 256 {
		if err := root.MkdirAll(filepath.Join(d.liveDir(), "data", fmt.Sprintf("%02x", i)), 0o700); err != nil {
			return err
		}
	}
	return nil
}

func lstatFile(root *os.Root, path string) (objectInfo, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return objectInfo{}, err
	}
	if !info.Mode().IsRegular() {
		return objectInfo{}, errNotRegular
	}
	return objectInfo{size: info.Size(), received: info.ModTime(), inHub: true}, nil
}

func (d diskObjects) stat(_ context.Context, ref objectRef) (objectInfo, error) {
	root, err := d.root()
	if err != nil {
		return objectInfo{}, err
	}
	defer root.Close()
	return lstatFile(root, d.livePath(ref))
}

func (d diskObjects) open(_ context.Context, ref objectRef, _ func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	root, err := d.root()
	if err != nil {
		return nil, objectInfo{}, err
	}
	defer root.Close()
	return openFile(root, d.livePath(ref))
}

func openFile(root *os.Root, path string) (io.ReadSeekCloser, objectInfo, error) {
	f, err := root.Open(path)
	if err != nil {
		return nil, objectInfo{}, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = os.ErrNotExist
	}
	if err != nil {
		return nil, objectInfo{}, errors.Join(err, f.Close())
	}
	return f, objectInfo{size: info.Size(), received: info.ModTime(), inHub: true}, nil
}

func (d diskObjects) list(ctx context.Context, kind string, sized bool, visit func(string, int64) error) error {
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	return walkLiveObjects(root, filepath.Join(d.liveDir(), kind), kind, func(_ string, entry os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		size, ok, err := entrySize(entry, sized)
		if err != nil || !ok {
			return err
		}
		return visit(entry.Name(), size)
	})
}

// entrySize keeps well-formed regular files; the size is read only when asked.
func entrySize(entry os.DirEntry, sized bool) (int64, bool, error) {
	if !hexName(entry.Name(), 64) || !entry.Type().IsRegular() {
		return 0, false, nil
	}
	if !sized {
		return 0, true, nil
	}
	info, err := entry.Info()
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return info.Size(), true, nil
}

func (d diskObjects) spool(context.Context) (*spoolFile, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	temp := filepath.Join(d.liveDir(), ".tmp", "upload-"+rand.Text())
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = errNoRepository
		}
		return nil, errors.Join(err, root.Close())
	}
	return &spoolFile{file: f, path: temp, root: root, durable: true}, nil
}

func (d diskObjects) put(_ context.Context, ref objectRef, file *spoolFile, received time.Time) error {
	path := d.livePath(ref)
	if err := file.root.Chtimes(file.path, received, received); err != nil {
		return err
	}
	if err := file.root.Link(file.path, path); err != nil {
		return err
	}
	file.stored = path
	return nil
}

func (d diskObjects) release(file *spoolFile) error {
	if file == nil || file.done {
		return nil
	}
	file.done = true
	defer file.root.Close()
	_ = file.file.Close()
	if err := file.root.Remove(file.path); err != nil {
		return err
	}
	if file.stored == "" {
		return nil
	}
	return syncDirectory(file.root, filepath.Dir(file.stored))
}

func (diskObjects) atomic() bool { return true }

func (d diskObjects) removeLock(_ context.Context, ref objectRef) (freed, trashed int64, err error) {
	root, err := d.root()
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	info, err := lstatFile(root, d.livePath(ref))
	if err != nil {
		return 0, 0, err
	}
	if err := root.Remove(d.livePath(ref)); err != nil {
		return 0, 0, err
	}
	return info.charge(), 0, nil
}

func (d diskObjects) trash(_ context.Context, ref objectRef, info objectInfo, now time.Time) (int64, error) {
	root, err := d.root()
	if err != nil {
		return 0, err
	}
	defer root.Close()
	dst := filepath.Join(d.trashDir(), trashDayOf(now), ref.kind, ref.name)
	if err := root.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return 0, err
	}
	return moveToTrash(root, d.livePath(ref), dst, info)
}

func moveToTrash(root *os.Root, src, dst string, info objectInfo) (int64, error) {
	delta := info.charge()
	if old, err := root.Lstat(dst); err == nil {
		if !old.Mode().IsRegular() {
			return 0, forbiddenStorage
		}
		if !info.received.Before(old.ModTime()) {
			return 0, root.Remove(src)
		}
		delta -= hubCharge(old.Size())
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if err := root.Rename(src, dst); err != nil {
		return 0, err
	}
	return delta, nil
}

func (d diskObjects) measure(context.Context, map[string]bool) (int64, int64, error) {
	used, err := sumStorageFiles(filepath.Join(d.base, d.liveDir()), true)
	if err != nil {
		return 0, 0, err
	}
	trash, err := sumStorageFiles(filepath.Join(d.base, d.trashDir()), false)
	return used, trash, err
}

// liveFiles visits the repository's files with their repository-relative paths.
func (d diskObjects) liveFiles(ctx context.Context, visit func(ref objectRef, size int64) error) error {
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	file := func(path string, entry os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(d.liveDir(), path)
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		ref, ok := refOf(filepath.ToSlash(rel))
		if !ok {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return visit(ref, info.Size())
	}
	if err := walkLiveObjects(root, d.liveDir(), "", file); err != nil {
		return err
	}
	for _, kind := range objectDirectories {
		if err := walkLiveObjects(root, filepath.Join(d.liveDir(), kind), kind, file); err != nil {
			return err
		}
	}
	return nil
}

// sumStorageFiles adds up what the files under dir are charged (S5-BUD-6).
func sumStorageFiles(dir string, skipTmp bool) (int64, error) {
	var bytes int64
	err := filepath.WalkDir(dir, func(_ string, entry os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.IsDir() && skipTmp && entry.Name() == ".tmp" {
			return filepath.SkipDir
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		bytes += hubCharge(info.Size())
		return nil
	})
	return bytes, err
}

func (d diskObjects) pruneTrash(ctx context.Context, now time.Time, days int) (int64, bool, error) {
	root, err := d.root()
	if err != nil {
		return 0, false, err
	}
	defer root.Close()
	removed := 0
	edited := false
	err = scanDirectory(root, d.trashDir(), func(entry os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() || !expiredTrashDay(entry.Name(), now, days) {
			return nil
		}
		edited = true
		if err := root.RemoveAll(filepath.Join(d.trashDir(), entry.Name())); err != nil {
			return err
		}
		removed++
		return nil
	})
	if removed != 0 {
		slog.InfoContext(ctx, "pruned backup trash", "server_id", d.server, "days", removed)
	}
	if !edited {
		return 0, false, err
	}
	trash, scanErr := sumStorageFiles(filepath.Join(d.base, d.trashDir()), false)
	return trash, scanErr == nil, errors.Join(err, scanErr)
}

func (d diskObjects) trashDays(ctx context.Context) ([]TrashDay, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var days []TrashDay
	err = scanDirectory(root, d.trashDir(), func(entry os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() || !validTrashDay(entry.Name()) {
			return nil
		}
		day := TrashDay{Day: entry.Name()}
		err := walkTrashDay(root, filepath.Join(d.trashDir(), day.Day), func(_, _ string, entry os.DirEntry) error {
			size, ok, err := entrySize(entry, true)
			if err != nil || !ok {
				return err
			}
			day.Files++
			day.Bytes += size
			return nil
		})
		days = append(days, day)
		return err
	})
	return mergeTrashDays(days), err
}

// walkTrash visits the trash files of days from since on, day by day.
func (d diskObjects) walkTrash(ctx context.Context, since string, visit func(day string, ref objectRef, path string, size int64) error) error {
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	var days []string
	if err := scanDirectory(root, d.trashDir(), func(entry os.DirEntry) error {
		if entry.IsDir() && validTrashDay(entry.Name()) && entry.Name() >= since {
			days = append(days, entry.Name())
		}
		return nil
	}); err != nil {
		return err
	}
	slices.Sort(days)
	for _, day := range days {
		dir := filepath.Join(d.trashDir(), day)
		if err := walkTrashDay(root, dir, func(kind, path string, entry os.DirEntry) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			size, ok, err := entrySize(entry, true)
			if err != nil || !ok {
				return err
			}
			return visit(day, objectRef{kind, entry.Name()}, path, size)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (d diskObjects) restoreTrash(ctx context.Context, since string) (TrashRestore, error) {
	var result TrashRestore
	root, err := d.root()
	if err != nil {
		return result, err
	}
	defer root.Close()
	err = d.walkTrash(ctx, since, func(_ string, ref objectRef, src string, _ int64) error {
		dst := d.livePath(ref)
		if err := root.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := root.Link(src, dst); errors.Is(err, os.ErrExist) {
			result.Skipped++
			return nil
		} else if err != nil {
			return err
		}
		if err := root.Remove(src); err != nil {
			return err
		}
		result.Moved++
		return nil
	})
	return result, err
}

func (d diskObjects) purge(ctx context.Context) error {
	if !validRepositoryServer(d.server) {
		return errors.New("invalid repository location")
	}
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{d.liveDir(), d.trashDir()} {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := root.RemoveAll(dir); err != nil {
			return err
		}
	}
	return nil
}

var errNotInBucket = errors.New("files are not in the bucket, the directory stays")

// strangers returns an error that names something in dir which is not restic's, such as a file that an interrupted rsync
// left: the directory could not be removed, and nothing would say why.
func (d diskObjects) strangers(root *os.Root, dir string) error {
	return scanDirectory(root, dir, func(entry os.DirEntry) error {
		path := filepath.Join(dir, entry.Name())
		rel, err := filepath.Rel(d.liveDir(), path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		_, file := refOf(rel)
		switch {
		case rel == ".tmp", file && !entry.IsDir():
			return nil
		case entry.IsDir() && (slices.Contains(objectDirectories, rel) || filepath.Dir(rel) == "data" && hexName(entry.Name(), 2)):
			return d.strangers(root, path)
		}
		return fmt.Errorf("the repository has moved, but its old directory holds something that is not restic's, %s: delete it if nobody needs it", path)
	})
}

// removeMoved deletes the repository directory after the move to the bucket (S14-MOV-5). It deletes nothing while a
// file there has not moved: that can be the only copy, such as one that "dumps trash restore" put back meanwhile.
func (d diskObjects) removeMoved(ctx context.Context, moved func(objectRef, int64) bool) error {
	if !validRepositoryServer(d.server) {
		return errors.New("invalid repository location")
	}
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	if err := d.strangers(root, d.liveDir()); err != nil {
		return err
	}
	for _, remove := range []bool{false, true} {
		kept := 0
		if err := d.liveFiles(ctx, func(ref objectRef, size int64) error {
			if !moved(ref, size) {
				kept++
				return nil
			}
			if remove {
				return root.Remove(d.livePath(ref))
			}
			return nil
		}); err != nil {
			return err
		}
		if kept != 0 {
			return fmt.Errorf("%d %w", kept, errNotInBucket)
		}
	}
	return d.removeDirectories(root)
}

// removeDirectories removes the empty directories of a repository and its unfinished uploads.
func (d diskObjects) removeDirectories(root *os.Root) error {
	if err := root.RemoveAll(filepath.Join(d.liveDir(), ".tmp")); err != nil {
		return err
	}
	var empty []string
	data := filepath.Join(d.liveDir(), "data")
	if err := scanDirectory(root, data, func(entry os.DirEntry) error {
		if entry.IsDir() {
			empty = append(empty, filepath.Join(data, entry.Name()))
		}
		return nil
	}); err != nil {
		return err
	}
	for _, kind := range objectDirectories {
		empty = append(empty, filepath.Join(d.liveDir(), kind))
	}
	for _, dir := range append(empty, d.liveDir()) {
		if err := root.Remove(dir); err != nil && !notExist(err) {
			return err
		}
	}
	return nil
}

func walkTrashDay(root *os.Root, dir string, visit func(kind, path string, entry os.DirEntry) error) error {
	for _, kind := range []string{"data", "index", "snapshots"} {
		from := filepath.Join(dir, kind)
		if err := scanDirectory(root, from, func(entry os.DirEntry) error {
			if !entry.Type().IsRegular() || !hexName(entry.Name(), 64) {
				return nil
			}
			return visit(kind, filepath.Join(from, entry.Name()), entry)
		}); err != nil {
			return err
		}
	}
	return nil
}

func scanDirectory(root *os.Root, path string, visit func(os.DirEntry) error) error {
	dir, err := root.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		batch, err := dir.ReadDir(64)
		for _, item := range batch {
			if err := visit(item); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func walkLiveObjects(root *os.Root, dir, kind string, visit func(string, os.DirEntry) error) error {
	scan := func(path string) error {
		return scanDirectory(root, path, func(entry os.DirEntry) error {
			return visit(filepath.Join(path, entry.Name()), entry)
		})
	}
	if kind != "data" {
		return scan(dir)
	}
	return scanDirectory(root, dir, func(entry os.DirEntry) error {
		if !entry.IsDir() || !hexName(entry.Name(), 2) {
			return nil
		}
		return scan(filepath.Join(dir, entry.Name()))
	})
}

func syncDirectory(root *os.Root, path string) error {
	dir, err := root.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
