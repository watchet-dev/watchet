package db

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// RemoveLeftovers removes the hub's own temporary files and folders that a process killed midway left in dir. The
// caller holds the lock under which they are made.
func RemoveLeftovers(dir string, patterns ...string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var result error
	for _, entry := range entries {
		if slices.ContainsFunc(patterns, func(pattern string) bool {
			match, _ := path.Match(pattern, entry.Name())
			return match
		}) {
			result = errors.Join(result, os.RemoveAll(filepath.Join(dir, entry.Name())))
		}
	}
	return result
}
