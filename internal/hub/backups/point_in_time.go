package backups

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type repositoryView struct {
	root   *os.Root
	server string
	asOf   int64
	days   []string
}

func (s *Storage) readRoot(r *http.Request) (*os.Root, *repositoryView, error) {
	grant, ok := readScope(r.Context())
	if !ok || grant.asOfMS == nil {
		root, err := os.OpenRoot(s.root)
		return root, nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(s.root))
	if err != nil {
		return nil, nil, err
	}
	view := &repositoryView{root: root, server: grant.repo.server, asOf: *grant.asOfMS}
	first := time.UnixMilli(view.asOf).UTC().Format(time.DateOnly)
	err = scanDirectory(root, filepath.Join("restic-trash", view.server), func(entry os.DirEntry) error {
		if entry.IsDir() && validTrashDay(entry.Name()) && entry.Name() >= first {
			view.days = append(view.days, entry.Name())
		}
		return nil
	})
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	slices.Sort(view.days)
	return root, view, nil
}

func validTrashDay(name string) bool {
	if len(name) != len(time.DateOnly) {
		return false
	}
	_, err := time.Parse(time.DateOnly, name)
	return err == nil
}

func (v *repositoryView) eligible(path string) (bool, error) {
	info, err := v.root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular() && info.ModTime().UnixMilli() <= v.asOf, nil
}

func (v *repositoryView) find(relative, kind, name string) (string, error) {
	if kind == "locks" {
		return "", os.ErrNotExist
	}
	live := filepath.Join("restic", relative)
	if ok, err := v.eligible(live); ok || err != nil {
		return live, err
	}
	if hasHistoricalTrash(kind) {
		for _, day := range v.days {
			path := filepath.Join("restic-trash", v.server, day, kind, name)
			if ok, err := v.eligible(path); ok || err != nil {
				return path, err
			}
		}
	}
	return "", os.ErrNotExist
}

func hasHistoricalTrash(kind string) bool {
	return kind == "data" || kind == "index" || kind == "snapshots"
}

func (v *repositoryView) walk(server, kind string, write func(os.DirEntry) error) error {
	if kind == "locks" {
		return nil
	}
	relative := filepath.Join(server, kind)
	if err := walkLiveObjects(v.root, filepath.Join("restic", relative), kind, func(path string, entry os.DirEntry) error {
		ok, err := v.eligible(path)
		if err != nil || !ok {
			return err
		}
		return write(entry)
	}); err != nil {
		return err
	}
	if !hasHistoricalTrash(kind) {
		return nil
	}
	for _, day := range v.days {
		dir := filepath.Join("restic-trash", v.server, day, kind)
		if err := scanDirectory(v.root, dir, func(entry os.DirEntry) error {
			name := entry.Name()
			if !hexName(name, 64) || !entry.Type().IsRegular() {
				return nil
			}
			live := filepath.Join(relative, name)
			if kind == "data" {
				live = filepath.Join(relative, name[:2], name)
			}
			preferred, err := v.find(live, kind, name)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if preferred == filepath.Join(dir, name) {
				return write(entry)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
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
