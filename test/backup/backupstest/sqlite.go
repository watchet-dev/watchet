//go:build itest || memtest || dbtest

package backupstest

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite" // Register the driver's database/sql implementation for generated fixtures.
)

// FillSQLite creates a valid database containing the requested amount of incompressible data.
func FillSQLite(t *testing.T, path string, mebibytes int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode=OFF; PRAGMA synchronous=OFF; CREATE TABLE fixture (value BLOB NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for range mebibytes {
		if _, err := db.ExecContext(ctx, "INSERT INTO fixture VALUES (randomblob(1048576))"); err != nil {
			t.Fatal(err)
		}
	}
}
