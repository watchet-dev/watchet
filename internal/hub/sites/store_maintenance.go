package sites

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func historyWorkspaces(ctx context.Context, q db.Querier) ([]string, error) {
	return collect(ctx, q, "SELECT id FROM workspaces WHERE purged_ms IS NULL ORDER BY id", func(row scanner) (id string, err error) {
		err = row.Scan(&id)
		return id, err
	})
}

func historySites(ctx context.Context, q db.Querier, ws string, before int64) ([]Site, error) {
	return collect(ctx, q, "SELECT id,created FROM sites WHERE workspace_id=? AND created<? ORDER BY id",
		func(row scanner) (s Site, err error) {
			err = row.Scan(&s.ID, &s.Created)
			return s, err
		}, ws, before)
}

func advanceWorkspaceRevisions(ctx context.Context, tx *db.Tx, ws string) error {
	if _, err := tx.ExecContext(ctx, "UPDATE sites SET config_rev=config_rev+1 WHERE workspace_id=?", ws); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE ssl_targets SET rev=rev+1 WHERE workspace_id=?", ws)
	return err
}

const pruneRawChecks = `DELETE FROM site_checks WHERE (site_id,ts_ms) IN (
 SELECT c.site_id,c.ts_ms FROM site_checks c JOIN sites s ON s.id=c.site_id
 WHERE c.site_id=? AND s.workspace_id=? AND c.ts_ms<? ORDER BY c.ts_ms LIMIT ?
)`

const pruneHourlyChecks = `DELETE FROM site_checks_1h WHERE (site_id,ts) IN (
 SELECT h.site_id,h.ts FROM site_checks_1h h JOIN sites s ON s.id=h.site_id
 WHERE h.site_id=? AND s.workspace_id=? AND h.ts<? ORDER BY h.ts LIMIT ?
)`

const pruneStatuses = `DELETE FROM site_status_log WHERE (site_id,ts_ms) IN (
 SELECT l.site_id,l.ts_ms FROM site_status_log l JOIN sites s ON s.id=l.site_id
 WHERE l.site_id=? AND s.workspace_id=? AND l.ts_ms<(
  SELECT MAX(p.ts_ms) FROM site_status_log p WHERE p.site_id=l.site_id AND p.ts_ms<?
 ) ORDER BY l.ts_ms LIMIT ?
)`

const purgeRawChecks = `DELETE FROM site_checks WHERE (site_id,ts_ms) IN (
 SELECT c.site_id,c.ts_ms FROM site_checks c JOIN sites s ON s.id=c.site_id
 WHERE c.site_id=? AND s.workspace_id=? ORDER BY c.ts_ms LIMIT ?
)`

const purgeHourlyChecks = `DELETE FROM site_checks_1h WHERE (site_id,ts) IN (
 SELECT h.site_id,h.ts FROM site_checks_1h h JOIN sites s ON s.id=h.site_id
 WHERE h.site_id=? AND s.workspace_id=? ORDER BY h.ts LIMIT ?
)`

const purgeStatuses = `DELETE FROM site_status_log WHERE (site_id,ts_ms) IN (
 SELECT l.site_id,l.ts_ms FROM site_status_log l JOIN sites s ON s.id=l.site_id
 WHERE l.site_id=? AND s.workspace_id=? ORDER BY l.ts_ms LIMIT ?
)`

const purgeLinks = `DELETE FROM ssl_target_sites WHERE (ssl_target_id,site_id) IN (
 SELECT l.ssl_target_id,l.site_id FROM ssl_target_sites l JOIN sites s ON s.id=l.site_id
 WHERE s.workspace_id=? ORDER BY l.site_id LIMIT ?
)`

const purgeSiteStates = `DELETE FROM site_state WHERE site_id IN (
 SELECT st.site_id FROM site_state st JOIN sites s ON s.id=st.site_id WHERE s.workspace_id=? ORDER BY st.site_id LIMIT ?
)`

const purgeSites = `DELETE FROM sites WHERE id IN (SELECT id FROM sites WHERE workspace_id=? ORDER BY id LIMIT ?)`

const purgeTargets = `DELETE FROM ssl_targets WHERE id IN (SELECT id FROM ssl_targets WHERE workspace_id=? ORDER BY id LIMIT ?)`

func workspacePurgeDue(ctx context.Context, q db.Querier, ws string, now int64) (bool, error) {
	var due bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces
 WHERE id=? AND status='deleted' AND purged_ms IS NULL AND purge_at<=?)`, ws, now).Scan(&due)
	return due, err
}

func deleteMaintenanceChunk(ctx context.Context, tx *db.Tx, query string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
