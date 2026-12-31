// Package migrated gives tests a database with every migration applied, copied from one that ran them. The migrations
// took most of the time of a test that only needs the tables; internal/hub/db tests the migrations themselves.
package migrated

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/version"
)

// sharedDir names a folder that the test binaries of one `make` run share: the first of them leaves its database there
// for the others. Make empties it before the run, so it never holds the schema of other code.
const sharedDir = "WATCHET_TEST_DATABASES"

var load = sync.OnceValues(func() ([]byte, error) {
	dir := os.Getenv(sharedDir)
	if dir == "" {
		return migrate()
	}
	shared := filepath.Join(dir, "migrated.db")
	data, err := os.ReadFile(shared)
	if !errors.Is(err, os.ErrNotExist) {
		return data, err
	}
	if data, err = migrate(); err != nil {
		return nil, err
	}
	return data, publish(shared, data)
})

// Open opens a migrated database at the path of the options and closes it after the test.
func Open(t testing.TB, options db.Options) *db.DB {
	t.Helper()
	if err := Copy(options.Path); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	return d
}

// Copy writes a migrated database to path.
func Copy(path string) error {
	data, err := load()
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func migrate() (data []byte, err error) {
	dir, err := os.MkdirTemp("", "watchet-migrated-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	ctx := context.Background()
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "migrating.db"), Clock: clock.Real()})
	if err != nil {
		return nil, err
	}
	snapshot := filepath.Join(dir, "migrated.db")
	_, err = d.Migrate(ctx, dir, version.Version)
	if err == nil {
		err = d.Snapshot(ctx, snapshot)
	}
	if err = errors.Join(err, d.Close(ctx)); err != nil {
		return nil, err
	}
	return os.ReadFile(snapshot)
}

// publish renames a complete file into place, so another test binary never reads half of one.
func publish(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), "migrated-*.tmp")
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return errors.Join(err, os.Remove(file.Name()))
	}
	return os.Rename(file.Name(), path)
}
