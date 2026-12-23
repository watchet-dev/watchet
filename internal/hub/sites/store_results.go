package sites

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func saveState(ctx context.Context, tx *db.Tx, ws, id string, s State) error {
	return affected(tx.ExecContext(ctx, `UPDATE site_state SET status=?,status_since_ms=?,consecutive_fails=?,consecutive_slow=?,
 last_check_ms=?,last_ok=?,last_latency_ms=?,last_status_code=?,last_error=?,last_counted_ms=?
 WHERE site_id=(SELECT id FROM sites WHERE workspace_id=? AND id=?)`,
		s.Status, s.StatusSinceMS, s.ConsecutiveFails, s.ConsecutiveSlow, s.LastCheckMS, s.LastOK,
		s.LastLatencyMS, s.LastStatusCode, s.LastError, s.LastCountedMS, ws, id))
}

func appendStatus(ctx context.Context, tx *db.Tx, ws, id, status string) (int64, error) {
	stamp := tx.Now().UnixMilli()
	err := tx.QueryRowContext(ctx, `INSERT INTO site_status_log(site_id,ts_ms,status)
 SELECT id,max(?,coalesce((SELECT max(ts_ms)+1 FROM site_status_log WHERE site_id=sites.id),?)),?
 FROM sites WHERE workspace_id=? AND id=? RETURNING ts_ms`, stamp, stamp, status, ws, id).Scan(&stamp)
	return stamp, notFound(err)
}

func setPauseFlag(ctx context.Context, tx *db.Tx, ws, id string, paused bool) error {
	return affected(tx.ExecContext(ctx, `UPDATE sites SET paused=?,config_rev=config_rev+1,updated=?
 WHERE workspace_id=? AND id=?`, paused, tx.Now().UnixMilli(), ws, id))
}

func targetLinked(ctx context.Context, q db.Querier, ws, id string) (bool, error) {
	var linked bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ssl_target_sites l
 JOIN ssl_targets t ON t.id=l.ssl_target_id WHERE t.workspace_id=? AND t.id=?)`, ws, id).Scan(&linked)
	return linked, err
}

func saveTLSResult(ctx context.Context, tx *db.Tx, ws string, t SSLTarget) error {
	sans, err := json.Marshal(append([]string{}, t.SANs...))
	if err != nil {
		return err
	}
	return affected(tx.ExecContext(ctx, `UPDATE ssl_targets SET consecutive_conn_fails=?,issuer=?,subject=?,serial=?,sans=?,
 not_before_ms=?,not_after_ms=?,chain_valid=?,hostname_ok=?,last_checked_ms=?,last_ok_ms=?,error=?
 WHERE workspace_id=? AND id=?`, t.ConsecutiveConnFails, t.Issuer, t.Subject, t.Serial, string(sans), t.NotBeforeMS,
		t.NotAfterMS, t.ChainValid, t.HostnameOK, t.LastCheckedMS, t.LastOKMS, t.Error, ws, t.ID))
}

func insertResultCheck(ctx context.Context, tx *db.Tx, ws, id string, row Check) (bool, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO site_checks (site_id,ts_ms,trigger,interval_s,ok,status_code,latency_ms,error)
 SELECT id,?,?,?,?,?,?,? FROM sites WHERE workspace_id=? AND id=? ON CONFLICT (site_id,ts_ms) DO NOTHING`,
		row.TSMS, row.Trigger, row.IntervalS, row.OK, row.StatusCode, row.LatencyMS, row.Error, ws, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n != 0, err
}

func sourceMute(ctx context.Context, q db.Querier, ws, id, source string) (*int64, error) {
	var stamp *int64
	switch source {
	case "site":
		err := q.QueryRowContext(ctx, "SELECT muted_until_ms FROM sites WHERE workspace_id=? AND id=?", ws, id).Scan(&stamp)
		return stamp, notFound(err)
	case "ssl":
		err := q.QueryRowContext(ctx, `SELECT CASE WHEN count(s.id)=0 THEN t.muted_until_ms
 WHEN count(s.id)=count(s.muted_until_ms) THEN min(s.muted_until_ms) END
 FROM ssl_targets t LEFT JOIN ssl_target_sites l ON l.ssl_target_id=t.id
 LEFT JOIN sites s ON s.id=l.site_id AND s.workspace_id=t.workspace_id
 WHERE t.workspace_id=? AND t.id=? GROUP BY t.id`, ws, id).Scan(&stamp)
		return stamp, notFound(err)
	default:
		return nil, db.ErrNotFound
	}
}

// lastObserved returns the start of the last check that counted, 0 for none.
func lastObserved(ctx context.Context, q db.Querier, ws, id, source string) (int64, error) {
	query := `SELECT coalesce(max(c.ts_ms),0) FROM site_checks c JOIN sites s ON s.id=c.site_id
 WHERE s.workspace_id=? AND c.site_id=? AND c.trigger<3`
	if source == "ssl" {
		query = "SELECT coalesce(max(last_checked_ms),0) FROM ssl_targets WHERE workspace_id=? AND id=?"
	}
	var last int64
	err := q.QueryRowContext(ctx, query, ws, id).Scan(&last)
	return last, err
}
