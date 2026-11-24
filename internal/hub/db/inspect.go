package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
)

// Inspect opens a database read-only for startup validation.
func Inspect(ctx context.Context, path string, inspect func(context.Context, Querier) error) (err error) {
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	conn, err := sql.Open("sqlite", sqliteDSN(path, "", "query_only(ON)")+"&mode=ro")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if err := checkConnectionVersion(ctx, conn); err != nil {
		return err
	}
	if err := checkForeignKeys(ctx, conn); err != nil {
		return err
	}
	return inspect(ctx, conn)
}

// HasTable reports whether the named table is present in the current schema.
func HasTable(ctx context.Context, q Querier, name string) (bool, error) {
	var exists bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?)", name).Scan(&exists)
	return exists, err
}

// SQLiteVersion returns the version of the database engine in use.
func SQLiteVersion(ctx context.Context, q Querier) (string, error) {
	var version string
	err := q.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&version)
	return version, err
}

// MigrationVersion reads the current Goose version from a database snapshot.
func MigrationVersion(ctx context.Context, q Querier) (int64, error) { return currentVersion(ctx, q) }

// QuickCheck checks the consistency of a database image.
func QuickCheck(ctx context.Context, q Querier) error {
	var result string
	if err := q.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("SQLite quick_check failed")
	}
	return nil
}
