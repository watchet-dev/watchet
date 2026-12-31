package hostmetrics

import (
	"context"
	"database/sql"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func offlineCandidates(ctx context.Context, q db.Querier, nowMS int64) ([]serverScope, error) {
	return readRows(ctx, q, `SELECT s.id,s.workspace_id FROM servers s JOIN workspaces w ON w.id=s.workspace_id
WHERE s.status='online' AND w.status='active' AND (s.last_sample_ms < ? - max(90,3*s.send_interval_s,3*s.sample_interval_s)*1000 OR s.last_sample_ms > ?)
 AND (s.grace_until_ms IS NULL OR s.grace_until_ms<=?) ORDER BY s.id`, func(r *sql.Rows) (serverScope, error) {
		var scope serverScope
		err := r.Scan(&scope.id, &scope.workspace)
		return scope, err
	}, nowMS, nowMS, nowMS)
}

func setWorkspaceGrace(ctx context.Context, tx *db.Tx, ws string, deadline int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE servers SET grace_until_ms=? WHERE workspace_id=?`, deadline, ws)
	return err
}
