package db

import (
	"context"
	"database/sql"
	"errors"
)

// Inspect opens a database read-only for startup validation.
func Inspect(ctx context.Context, path string, inspect func(context.Context, Querier) error) (err error) {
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
