package sites

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// domainEligibleWhere selects targets whose domain is checked (S12-CFG-1, S12-CFG-2): enabled, in an active
// workspace, with an unpaused linked site or none, and switched on by the target or a linked site.
const domainEligibleWhere = ` w.status='active' AND t.enabled=1
 AND (NOT EXISTS(SELECT 1 FROM ssl_target_sites l WHERE l.ssl_target_id=t.id)
  OR EXISTS(SELECT 1 FROM ssl_target_sites l JOIN sites s ON s.id=l.site_id WHERE l.ssl_target_id=t.id AND s.paused=0))
 AND (t.check_domain=1
  OR EXISTS(SELECT 1 FROM ssl_target_sites l JOIN sites s ON s.id=l.site_id WHERE l.ssl_target_id=t.id AND s.check_domain=1))`

func domainTargets(ctx context.Context, q db.Querier) ([]domainTarget, error) {
	return collect(ctx, q, `SELECT t.workspace_id,w.slug,t.id,t.host,t.port,t.domain,t.domain_expires_ms,t.domain_error,
 t.domain_checked_ms FROM ssl_targets t JOIN workspaces w ON w.id=t.workspace_id WHERE`+domainEligibleWhere+`
 ORDER BY t.workspace_id,t.id`, func(row scanner) (t domainTarget, err error) {
		err = row.Scan(&t.ws, &t.slug, &t.id, &t.host, &t.port, &t.current.domain, &t.current.expires,
			&t.current.err, &t.current.checked)
		return t, err
	})
}

func domainEligible(ctx context.Context, q db.Querier, ws, id, host string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM ssl_targets t JOIN workspaces w ON w.id=t.workspace_id
 WHERE t.workspace_id=? AND t.id=? AND t.host=? AND`+domainEligibleWhere, ws, id, host).Scan(&n)
	return n == 1, err
}

func readLookups(ctx context.Context, q db.Querier, names []string) (map[string]lookupRow, error) {
	rows := make(map[string]lookupRow)
	if len(names) == 0 {
		return rows, nil
	}
	list, err := json.Marshal(names)
	if err != nil {
		return nil, err
	}
	type named struct {
		name string
		row  lookupRow
	}
	items, err := collect(ctx, q, `SELECT name,state,expires_ms,error,checked_ms,next_ms FROM domain_lookups
 WHERE name IN (SELECT value FROM json_each(?))`, func(r scanner) (n named, err error) {
		err = r.Scan(&n.name, &n.row.state, &n.row.expires, &n.row.err, &n.row.checkedMS, &n.row.nextMS)
		return n, err
	}, string(list))
	for _, item := range items {
		rows[item.name] = item.row
	}
	return rows, err
}

func storeLookupAnswer(ctx context.Context, tx *db.Tx, name, state, source string, expires *int64, checked, next int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO domain_lookups (name,state,expires_ms,error,source,fails,checked_ms,next_ms)
 VALUES (?,?,?,'',?,0,?,?) ON CONFLICT (name) DO UPDATE SET state=excluded.state,expires_ms=excluded.expires_ms,
 error='',source=excluded.source,fails=0,checked_ms=excluded.checked_ms,next_ms=excluded.next_ms`,
		name, state, expires, source, checked, next)
	return err
}

// storeLookupFailure keeps the last answer and retries after 1, 2, 4 ... hours, at most 24 (S12-LKP-4).
func storeLookupFailure(ctx context.Context, tx *db.Tx, name, code string, checked int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO domain_lookups (name,state,error,fails,checked_ms,next_ms)
 VALUES (?,'pending',?,1,?,?+3600000) ON CONFLICT (name) DO UPDATE SET error=excluded.error,fails=fails+1,
 checked_ms=excluded.checked_ms,next_ms=excluded.checked_ms+min(3600000<<min(fails,5),86400000)`,
		name, code, checked, checked)
	return err
}

func saveDomain(ctx context.Context, tx *db.Tx, ws, id string, e domainEval) error {
	return affected(tx.ExecContext(ctx, `UPDATE ssl_targets SET domain=?,domain_expires_ms=?,domain_error=?,
 domain_checked_ms=? WHERE workspace_id=? AND id=?`, e.domain, e.expires, e.err, e.checked, ws, id))
}

func clearDomainCheck(ctx context.Context, tx *db.Tx, ws, id string) error {
	_, err := tx.ExecContext(ctx, "UPDATE ssl_targets SET domain_checked_ms=NULL WHERE workspace_id=? AND id=?", ws, id)
	return err
}

func deleteLookups(ctx context.Context, tx *db.Tx, before int64) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM domain_lookups WHERE next_ms<?", before)
	return err
}
