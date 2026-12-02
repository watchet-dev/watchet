package alerttest

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func createTable(ctx context.Context, tx *db.Tx) error {
	_, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS alerttest_rows (id TEXT PRIMARY KEY, source_id TEXT NOT NULL, action TEXT NOT NULL) STRICT")
	return err
}

func insertRow(ctx context.Context, tx *db.Tx, id, sourceID, action string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO alerttest_rows (id, source_id, action) VALUES (?, ?, ?)", id, sourceID, action)
	return err
}
