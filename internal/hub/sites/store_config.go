package sites

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

func updateSite(ctx context.Context, tx *db.Tx, ws string, s Site) error {
	tags, err := json.Marshal(s.Tags)
	if err != nil {
		return err
	}
	records, err := json.Marshal(append([]string{}, s.DNSRecords...))
	if err != nil {
		return err
	}
	conditions, err := encodeConditions(s.Conditions)
	if err != nil {
		return err
	}
	return affected(tx.ExecContext(ctx, `UPDATE sites SET name=?,host=?,port=?,url=?,method=?,body_sealed=?,headers=?,tags=?,
 interval_s=?,timeout_ms=?,expected_status=?,keyword=?,keyword_mode=?,follow_redirects=?,tls_skip_verify=?,
 fail_threshold=?,latency_threshold_ms=?,check_ssl=?,check_domain=?,muted_until_ms=?,group_id=?,
 dns_type=?,dns_mode=?,dns_records=?,dns_server=?,conditions=?,updated=?,config_rev=config_rev+1 WHERE workspace_id=? AND id=?`,
		s.Name, s.Host, s.Port, s.URL, s.Method, s.bodyEnvelope, s.headerEnvelope, string(tags), s.IntervalS, s.TimeoutMS,
		s.ExpectedStatus, s.Keyword, s.KeywordMode, s.FollowRedirects, s.InsecureTLS, s.FailThreshold,
		s.LatencyThresholdMS, s.CheckSSL, s.CheckDomain, s.MutedUntilMS, s.GroupID, s.DNSType, s.DNSMode, string(records),
		s.DNSServer, conditions, tx.Now().UnixMilli(), ws, s.ID))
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
 group_id=CASE WHEN auto_created=0 THEN ? END,consecutive_conn_fails=?,updated=?,rev=rev+1 WHERE workspace_id=? AND id=?`,
		t.Enabled, t.CheckDomain && !t.AutoCreated, t.MutedUntilMS, t.GroupID, t.ConsecutiveConnFails, tx.Now().UnixMilli(),
		ws, t.ID))
}

// SiteGroupCounts counts a workspace's sites per group (a groups.Counter).
func SiteGroupCounts(ctx context.Context, q db.Querier, ws string) (map[string]int, error) {
	return groups.ScanCounts(q.QueryContext(ctx, `SELECT group_id,count(*) FROM sites WHERE workspace_id=? AND group_id IS NOT NULL
 GROUP BY group_id`, ws))
}

// TargetGroupCounts counts a workspace's standalone SSL targets per group (a groups.Counter).
func TargetGroupCounts(ctx context.Context, q db.Querier, ws string) (map[string]int, error) {
	return groups.ScanCounts(q.QueryContext(ctx, `SELECT group_id,count(*) FROM ssl_targets WHERE workspace_id=?
 AND auto_created=0 AND group_id IS NOT NULL GROUP BY group_id`, ws))
}

// SiteObjects lists a workspace's sites for maintenance windows (a windows.Lister).
func SiteObjects(ctx context.Context, q db.Querier, ws string) ([]windows.Item, error) {
	return collect(ctx, q, "SELECT id,name,group_id FROM sites WHERE workspace_id=?", scanObject, ws)
}

// TargetObjects lists a workspace's standalone SSL targets for maintenance windows (a windows.Lister).
func TargetObjects(ctx context.Context, q db.Querier, ws string) ([]windows.Item, error) {
	return collect(ctx, q, "SELECT id,host,group_id FROM ssl_targets WHERE workspace_id=? AND auto_created=0", scanObject, ws)
}

func scanObject(row scanner) (item windows.Item, err error) {
	err = row.Scan(&item.ID, &item.Name, &item.GroupID)
	return item, err
}

// setSiteGroup moves a site to a group, or out of any for nil, without a new configuration revision (S17-BLK-3).
func setSiteGroup(ctx context.Context, tx *db.Tx, ws, id string, group *string) error {
	return affected(tx.ExecContext(ctx, `UPDATE sites SET group_id=?,updated=? WHERE workspace_id=? AND id=?`,
		group, tx.Now().UnixMilli(), ws, id))
}

// setTargetGroup moves a standalone target to a group, or out of any for nil.
func setTargetGroup(ctx context.Context, tx *db.Tx, ws, id string, group *string) error {
	return affected(tx.ExecContext(ctx, `UPDATE ssl_targets SET group_id=?,updated=? WHERE workspace_id=? AND id=?
 AND auto_created=0`, group, tx.Now().UnixMilli(), ws, id))
}

// targetWatched reports whether checks of a target go on: it stands alone or has a site that is not paused.
func targetWatched(ctx context.Context, q db.Querier, ws, id string) (bool, error) {
	var watched bool
	err := q.QueryRowContext(ctx, `SELECT count(s.id)=0 OR count(CASE WHEN s.paused=0 THEN 1 END)>0 FROM ssl_target_sites l
 JOIN sites s ON s.id=l.site_id WHERE s.workspace_id=? AND l.ssl_target_id=?`, ws, id).Scan(&watched)
	return watched, err
}

func deleteTarget(ctx context.Context, tx *db.Tx, ws, id string) error {
	if err := alerting.DropOverride(ctx, tx, ws, sslExpiry, id); err != nil {
		return err
	}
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

// plainBodies lists up to limit sites of any workspace whose body is still in the column of older hubs.
func plainBodies(ctx context.Context, q db.Querier, limit int) (sites []Site, err error) {
	rows, err := q.QueryContext(ctx, "SELECT id,body FROM sites WHERE body<>'' ORDER BY id LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var s Site
		if err := rows.Scan(&s.ID, &s.Body); err != nil {
			return nil, err
		}
		sites = append(sites, s)
	}
	return sites, rows.Err()
}

// clearFreed makes SQLite overwrite what a write frees, until the returned function restores the setting.
func clearFreed(ctx context.Context, tx *db.Tx) (func() error, error) {
	var before, now int
	if err := tx.QueryRowContext(ctx, "PRAGMA secure_delete").Scan(&before); err != nil {
		return nil, err
	}
	if err := tx.QueryRowContext(ctx, "PRAGMA secure_delete=ON").Scan(&now); err != nil {
		return nil, err
	}
	return func() error {
		return tx.QueryRowContext(ctx, "PRAGMA secure_delete="+[]string{"OFF", "ON", "FAST"}[before]).Scan(&now)
	}, nil
}

func storeSealedBody(ctx context.Context, tx *db.Tx, id, sealed string) error {
	return affected(tx.ExecContext(ctx, "UPDATE sites SET body='',body_sealed=? WHERE id=?", sealed, id))
}
