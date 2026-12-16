package apptest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/version"
)

// migrated is a database with every migration applied, built once per test binary: running the migrations took
// most of each fixture's start-up. Migrations themselves are tested in internal/hub/db and against the binary.
var migrated struct {
	once sync.Once
	data []byte
	err  error
}

// seedDatabase gives a data dir without a database the migrated one; a dir that has one keeps it.
func seedDatabase(dir string) error {
	path := filepath.Join(dir, "watchet.db")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	migrated.once.Do(func() { migrated.data, migrated.err = migrateTemplate() })
	if migrated.err != nil {
		return migrated.err
	}
	return os.WriteFile(path, migrated.data, 0o600)
}

func migrateTemplate() (data []byte, err error) {
	dir, err := os.MkdirTemp("", "watchet-apptest-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	ctx := context.Background()
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "migrating.db"), Clock: clock.Real()})
	if err != nil {
		return nil, err
	}
	snapshot := filepath.Join(dir, "watchet.db")
	_, err = d.Migrate(ctx, dir, version.Version)
	if err == nil {
		err = d.Snapshot(ctx, snapshot)
	}
	if err = errors.Join(err, d.Close(ctx)); err != nil {
		return nil, err
	}
	return os.ReadFile(snapshot)
}
