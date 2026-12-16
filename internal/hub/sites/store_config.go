package sites

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func updateSite(ctx context.Context, tx *db.Tx, ws string, s Site) error {
	tags, err := json.Marshal(s.Tags)
	if err != nil {
		return err
	}
	return affected(tx.ExecContext(ctx, `UPDATE sites SET name=?,host=?,port=?,url=?,method=?,body=?,headers=?,tags=?,
 interval_s=?,timeout_ms=?,expected_status=?,keyword=?,keyword_mode=?,follow_redirects=?,tls_skip_verify=?,
 fail_threshold=?,latency_threshold_ms=?,check_ssl=?,check_domain=?,muted_until_ms=?,updated=?,config_rev=config_rev+1
 WHERE workspace_id=? AND id=?`,
		s.Name, s.Host, s.Port, s.URL, s.Method, s.Body, s.headerEnvelope, string(tags), s.IntervalS, s.TimeoutMS,
		s.ExpectedStatus, s.Keyword, s.KeywordMode, s.FollowRedirects, s.InsecureTLS, s.FailThreshold,
		s.LatencyThresholdMS, s.CheckSSL, s.CheckDomain, s.MutedUntilMS, tx.Now().UnixMilli(), ws, s.ID))
}

func deleteSite(ctx context.Context, tx *db.Tx, ws, id string) error {
	return affected(tx.ExecContext(ctx, "DELETE FROM sites WHERE workspace_id=? AND id=?", ws, id))
}

func countSites(ctx context.Context, q db.Querier, ws string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM sites WHERE workspace_id=?", ws).Scan(&n)
	return n, err
}

func countUserTargets(ctx context.Context, q db.Querier, ws string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM ssl_targets WHERE workspace_id=? AND auto_created=0", ws).Scan(&n)
	return n, err
}

func targetByAddress(ctx context.Context, q db.Querier, ws, host string, port int) (SSLTarget, error) {
	return scanTarget(q.QueryRowContext(ctx, targetSelect+" AND host=? AND port=?", ws, host, port))
}

func updateTarget(ctx context.Context, tx *db.Tx, ws string, t SSLTarget) error {
	return affected(tx.ExecContext(ctx, `UPDATE ssl_targets SET enabled=?,check_domain=?,muted_until_ms=?,
 consecutive_conn_fails=?,updated=?,rev=rev+1 WHERE workspace_id=? AND id=?`,
		t.Enabled, t.CheckDomain && !t.AutoCreated, t.MutedUntilMS, t.ConsecutiveConnFails, tx.Now().UnixMilli(), ws, t.ID))
}

func deleteTarget(ctx context.Context, tx *db.Tx, ws, id string) error {
	return affected(tx.ExecContext(ctx, "DELETE FROM ssl_targets WHERE workspace_id=? AND id=?", ws, id))
}

func unlinkSite(ctx context.Context, tx *db.Tx, ws, targetID, siteID string) error {
	return affected(tx.ExecContext(ctx, `DELETE FROM ssl_target_sites WHERE ssl_target_id=(SELECT id FROM ssl_targets WHERE workspace_id=? AND id=?)
 AND site_id=(SELECT id FROM sites WHERE workspace_id=? AND id=?)`, ws, targetID, ws, siteID))
}

func linkCount(ctx context.Context, q db.Querier, ws, id string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM ssl_target_sites l JOIN ssl_targets t ON t.id=l.ssl_target_id
 WHERE t.workspace_id=? AND t.id=?`, ws, id).Scan(&n)
	return n, err
}

func bumpTarget(ctx context.Context, tx *db.Tx, ws, id string, reset bool) (int64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx, `UPDATE ssl_targets SET rev=rev+1,
 consecutive_conn_fails=CASE WHEN ? THEN 0 ELSE consecutive_conn_fails END
 WHERE workspace_id=? AND id=? RETURNING rev`, reset, ws, id).Scan(&rev)
	return rev, notFound(err)
}

func targetSites(ctx context.Context, q db.Querier, ws, id string) ([]LinkedSite, error) {
	return collect(ctx, q, `SELECT s.id,s.name FROM ssl_target_sites l JOIN sites s ON s.id=l.site_id
 JOIN ssl_targets t ON t.id=l.ssl_target_id AND t.workspace_id=s.workspace_id
 WHERE t.workspace_id=? AND t.id=? ORDER BY s.name,s.id`,
		func(row scanner) (item LinkedSite, err error) {
			err = row.Scan(&item.ID, &item.Name)
			return item, err
		}, ws, id)
}
