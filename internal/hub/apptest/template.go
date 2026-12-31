package apptest

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/watchet-dev/watchet/test/migrated"
)

// seedDatabase gives a data dir without a database a migrated one; a dir that has one keeps it.
func seedDatabase(dir string) error {
	path := filepath.Join(dir, "watchet.db")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return migrated.Copy(path)
}
