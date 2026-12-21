package backups

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// shrinkBaseline reads a job's shrink_alert and the dump sizes of its newest successful runs other than run.
func shrinkBaseline(ctx context.Context, q db.Querier, job, run string, limit int) (bool, []int64, error) {
	var enabled bool
	if err := storeError(q.QueryRowContext(ctx, `SELECT shrink_alert FROM backup_jobs WHERE id=?`, job).Scan(&enabled)); err != nil || !enabled {
		return false, nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT dump_bytes FROM backup_runs
WHERE job_id=? AND id<>? AND status='success' AND dump_bytes IS NOT NULL
ORDER BY coalesce(finished_ms,created_ms) DESC, id DESC LIMIT ?`, job, run, limit)
	if err != nil {
		return false, nil, err
	}
	defer rows.Close()
	var sizes []int64
	for rows.Next() {
		var size int64
		if err := rows.Scan(&size); err != nil {
			return false, nil, err
		}
		sizes = append(sizes, size)
	}
	return true, sizes, rows.Err()
}
