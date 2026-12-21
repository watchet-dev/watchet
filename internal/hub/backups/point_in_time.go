package backups

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// diskView is a disk repository as of a time: live files received by then, else the trash of later days.
type diskView struct {
	disk diskObjects
	asOf int64
	days []string
}

func (d diskObjects) view(ctx context.Context, asOf time.Time) (repoView, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	view := &diskView{disk: d, asOf: asOf.UnixMilli()}
	first := asOf.UTC().Format(time.DateOnly)
	err = scanDirectory(root, d.trashDir(), func(entry os.DirEntry) error {
		if entry.IsDir() && validTrashDay(entry.Name()) && entry.Name() >= first {
			view.days = append(view.days, entry.Name())
		}
		return ctx.Err()
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(view.days)
	return view, nil
}

func validTrashDay(name string) bool {
	if len(name) != len(time.DateOnly) {
		return false
	}
	_, err := time.Parse(time.DateOnly, name)
	return err == nil
}

func (v *diskView) eligible(root *os.Root, path string) (bool, error) {
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular() && info.ModTime().UnixMilli() <= v.asOf, nil
}

func (v *diskView) find(root *os.Root, ref objectRef) (string, error) {
	if ref.kind == "locks" {
		return "", os.ErrNotExist
	}
	live := v.disk.livePath(ref)
	if ok, err := v.eligible(root, live); ok || err != nil {
		return live, err
	}
	if hasHistoricalTrash(ref.kind) {
		for _, day := range v.days {
			path := filepath.Join(v.disk.trashDir(), day, ref.kind, ref.name)
			if ok, err := v.eligible(root, path); ok || err != nil {
				return path, err
			}
		}
	}
	return "", os.ErrNotExist
}

func (v *diskView) open(_ context.Context, ref objectRef, _ func(int64) int64) (io.ReadSeekCloser, objectInfo, error) {
	root, err := v.disk.root()
	if err != nil {
		return nil, objectInfo{}, err
	}
	defer root.Close()
	path, err := v.find(root, ref)
	if err != nil {
		return nil, objectInfo{}, err
	}
	return openFile(root, path)
}

func (v *diskView) list(ctx context.Context, kind string, sized bool, visit func(string, int64) error) error {
	if kind == "locks" {
		return nil
	}
	root, err := v.disk.root()
	if err != nil {
		return err
	}
	defer root.Close()
	emit := func(entry os.DirEntry) error {
		size, ok, err := entrySize(entry, sized)
		if err != nil || !ok {
			return err
		}
		return visit(entry.Name(), size)
	}
	if err := walkLiveObjects(root, filepath.Join(v.disk.liveDir(), kind), kind, func(path string, entry os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		ok, err := v.eligible(root, path)
		if err != nil || !ok {
			return err
		}
		return emit(entry)
	}); err != nil {
		return err
	}
	if !hasHistoricalTrash(kind) {
		return nil
	}
	for _, day := range v.days {
		dir := filepath.Join(v.disk.trashDir(), day, kind)
		if err := scanDirectory(root, dir, func(entry os.DirEntry) error {
			name := entry.Name()
			if !hexName(name, 64) || !entry.Type().IsRegular() {
				return nil
			}
			preferred, err := v.find(root, objectRef{kind, name})
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if preferred == filepath.Join(dir, name) {
				return emit(entry)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
