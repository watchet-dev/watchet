// Package counters allocates monotonic identifiers in the caller's transaction.
package counters

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Next returns 1 for a new counter or advances an existing counter by one.
func Next(ctx context.Context, tx *db.Tx, name string) (int64, error) {
	var value int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO counters (name, value) VALUES (?, 1)
		ON CONFLICT(name) DO UPDATE SET value = value + 1
		RETURNING value`, name).Scan(&value)
	return value, err
}
