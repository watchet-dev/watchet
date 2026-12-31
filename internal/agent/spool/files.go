package spool

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WriteAtomic commits a private file and its directory entry before returning.
func WriteAtomic(path string, data []byte, order time.Time) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if !order.IsZero() {
		if err := os.Chtimes(f.Name(), order, order); err != nil {
			return err
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	return SyncDir(dir)
}

// SetAside renames a damaged <name>.json to <name>.bad, so that nothing reads it again and it can still be looked at.
func SetAside(path string, cause error) {
	aside := strings.TrimSuffix(path, ".json") + ".bad"
	if err := os.Rename(path, aside); err != nil {
		slog.Warn("skipped a damaged file", "file", path, "error", cause, "rename_error", err)
		return
	}
	slog.Warn("set a damaged file aside", "file", aside, "error", cause)
}

func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
