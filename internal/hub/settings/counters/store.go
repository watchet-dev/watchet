// Package counters allocates monotonic identifiers in the caller's transaction.
package counters

import (
	"context"
	"errors"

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

// AdvanceAfterRestore keeps counters ahead of the backup and replaced database.
func AdvanceAfterRestore(ctx context.Context, tx *db.Tx, latest map[string]int64) error {
	if _, err := tx.ExecContext(ctx, "UPDATE counters SET value=value+?", RestoreAdvance); err != nil {
		return err
	}
	for name, value := range latest {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO counters(name, value) VALUES (?, ? + 1)
			ON CONFLICT(name) DO UPDATE SET value = excluded.value WHERE excluded.value > counters.value`, name, value); err != nil {
			return err
		}
	}
	return nil
}

// Values reads all counter high-water marks from a snapshot.
func Values(ctx context.Context, q db.Querier) (values map[string]int64, err error) {
	rows, err := q.QueryContext(ctx, "SELECT name,value FROM counters")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	values = make(map[string]int64)
	for rows.Next() {
		var name string
		var value int64
		if err := rows.Scan(&name, &value); err != nil {
			return nil, err
		}
		values[name] = value
	}
	return values, rows.Err()
}

// RestoreAdvance is the increment applied to each restored counter.
const RestoreAdvance int64 = 10000
