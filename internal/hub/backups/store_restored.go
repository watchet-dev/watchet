package backups

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// applyErrorsMigration added the errors of a change that could not be applied; a restored backup may be older.
const applyErrorsMigration = 23

// withdrawApprovals returns approved storage changes to their proposal and reports how many.
func withdrawApprovals(ctx context.Context, tx *db.Tx) (int64, error) {
	version, err := db.MigrationVersion(ctx, tx)
	if err != nil {
		return 0, err
	}
	now := tx.Now().UnixMilli()
	if version >= applyErrorsMigration {
		if _, err := tx.ExecContext(ctx, `UPDATE backup_repos SET unreadable_since_ms=NULL,updated=? WHERE unreadable_since_ms IS NOT NULL`, now); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE backup_targets SET apply_error='',apply_error_ms=NULL,updated=? WHERE state='approved'`, now); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE backup_targets SET state='proposed',approved_by=NULL,approved_ms=NULL,effective_ms=NULL,
updated=? WHERE state='approved'`, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// dropPendingRetention forgets the waiting reductions of retention and reports how many.
func dropPendingRetention(ctx context.Context, tx *db.Tx) (int64, error) {
	res, err := tx.ExecContext(ctx, `UPDATE backup_jobs SET retention_pending=NULL,retention_effective_ms=NULL,updated=?
WHERE retention_pending IS NOT NULL`, tx.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
