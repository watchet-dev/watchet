package db

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestS22_MIG_1_DNSUpgrade upgrades rows of the three older types with every child table filled: each keeps all its
// values, and its state, history, rollups, certificate link and incidents stay attached.
func TestS22_MIG_1_DNSUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 30); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1);
INSERT INTO item_groups (id, workspace_id, name, created, updated) VALUES ('group', 'ws', 'Prod', 1, 1);
INSERT INTO sites (id, workspace_id, type, name, url, host, port, method, body, headers, interval_s, timeout_ms,
                   expected_status, keyword, keyword_mode, follow_redirects, tls_skip_verify, tags, fail_threshold,
                   latency_threshold_ms, check_ssl, check_domain, paused, muted_until_ms, config_rev, created, updated,
                   group_id, body_sealed) VALUES
 ('api', 'ws', 'http', 'API', 'https://api.example.test/health', '', NULL, 'POST', '{"plain":1}', 'sealed-headers', 120,
  5000, '200,204', 'ok', 'not_contains', 0, 0, '["prod","eu"]', 3, 800, 1, 1, 0, 99999, 7, 2, 3, 'group', 'sealed-body'),
 ('db', 'ws', 'tcp', 'DB', '', 'db.example.test', 5432, 'GET', '', '', 60, 10000, '200-399', '', 'contains', 1, 0, '[]', 2,
  0, 0, 0, 1, NULL, 4, 5, 6, NULL, ''),
 ('gw', 'ws', 'ping', 'Gateway', '', 'gw.example.test', NULL, 'GET', '', '', 60, 10000, '200-399', '', 'contains', 1, 0,
  '[]', 2, 0, 0, 0, 0, NULL, 1, 7, 8, NULL, '');
INSERT INTO site_state (site_id, status, status_since_ms, consecutive_fails, last_check_ms, last_ok, last_latency_ms,
                        last_status_code, last_error)
VALUES ('api', 'down', 10, 3, 11, 0, 40, 503, 'status 503');
INSERT INTO site_status_log (site_id, ts_ms, status) VALUES ('api', 10, 'down');
INSERT INTO site_checks (site_id, ts_ms, trigger, interval_s, ok, status_code, latency_ms, error)
VALUES ('api', 11, 0, 120, 0, 503, 40, 'status 503');
INSERT INTO site_checks_1h (site_id, ts, checks, fails, avg_ms, p95_ms, max_ms, down_s, paused_s, unknown_s, hist)
VALUES ('api', 0, 4, 1, 30, 40, 40, 60, 0, 0, x'01');
INSERT INTO ssl_targets (id, workspace_id, host, auto_created, created, updated)
VALUES ('cert', 'ws', 'api.example.test', 1, 1, 1);
INSERT INTO ssl_target_sites VALUES ('cert', 'api');
INSERT INTO incidents (id, workspace_id, source_type, source_id, source_name, kind, severity, state, dedupe_key,
                       cause, url, started_ms, last_seen_ms, created, updated)
VALUES ('down', 'ws', 'site', 'api', 'API', 'site_down', 'critical', 'open', 'ws:site:api:site_down', 'status 503',
        '/w/team/sites/api', 10, 11, 10, 11);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage22")
	if err != nil || result.From != 30 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	const noDNS = " AND dns_type='' AND dns_mode='' AND dns_records='[]' AND dns_server=''"
	for _, where := range []string{
		`sites WHERE id='api' AND workspace_id='ws' AND type='http' AND host='' AND port IS NULL AND name='API'
			AND url='https://api.example.test/health' AND method='POST' AND body='{"plain":1}' AND headers='sealed-headers'
			AND interval_s=120 AND timeout_ms=5000 AND expected_status='200,204' AND keyword='ok'
			AND keyword_mode='not_contains' AND follow_redirects=0 AND tls_skip_verify=0 AND tags='["prod","eu"]'
			AND fail_threshold=3 AND latency_threshold_ms=800 AND check_ssl=1 AND check_domain=1 AND paused=0
			AND muted_until_ms=99999 AND config_rev=7 AND created=2 AND updated=3 AND group_id='group'
			AND body_sealed='sealed-body'` + noDNS,
		`sites WHERE id='db' AND type='tcp' AND host='db.example.test' AND port=5432 AND paused=1 AND config_rev=4
			AND created=5 AND updated=6 AND group_id IS NULL` + noDNS,
		"sites WHERE id='gw' AND type='ping' AND host='gw.example.test' AND port IS NULL" + noDNS,
		"site_state WHERE site_id='api' AND status='down' AND consecutive_fails=3 AND last_status_code=503",
		"site_status_log WHERE site_id='api' AND status='down'",
		"site_checks WHERE site_id='api' AND ts_ms=11 AND error='status 503'",
		"site_checks_1h WHERE site_id='api' AND checks=4 AND hist=x'01'",
		"ssl_target_sites WHERE ssl_target_id='cert' AND site_id='api'",
		"incidents WHERE id='down' AND source_id='api' AND state='open'",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
	var violations int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&violations); err != nil || violations != 0 {
		t.Fatalf("foreign key check = %d, %v", violations, err)
	}
	// The child tables still reference sites and still cascade, and a deleted group still leaves its sites.
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "DELETE FROM item_groups; DELETE FROM ssl_target_sites")
	}); err != nil {
		t.Fatal(err)
	}
	var grouped int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM sites WHERE id='api' AND group_id IS NULL").Scan(&grouped); err != nil || grouped != 1 {
		t.Errorf("sites of a deleted group = %d, %v", grouped, err)
	}
	if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, "DELETE FROM sites WHERE id='api'") }); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"site_state", "site_status_log", "site_checks", "site_checks_1h"} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE site_id='api'").Scan(&n); err != nil || n != 0 {
			t.Errorf("%s kept %d rows of a deleted site, %v", table, n, err)
		}
	}
	assertGoldenSchema(ctx, t, d.Reader())
}

func TestS22_MIG_2_DNSConstraints(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1)")
	}); err != nil {
		t.Fatal(err)
	}
	const columns = "type, url, host, port, dns_type, dns_mode, dns_records, dns_server, check_domain"
	list := func(n int) string { return "'[" + strings.TrimSuffix(strings.Repeat(`"a",`, n), ",") + "]'" }
	for _, tc := range []struct {
		name, values string
		ok           bool
	}{
		{"exact", "'dns', '', 'example.test', NULL, 'MX', 'exact', " + list(1) + ", '', 0", true},
		{"twenty with a server", "'dns', '', 'example.test', NULL, 'A', 'contains', " + list(20) + ", 'ns.example.test:5353', 0", true},
		{"absent", "'dns', '', 'example.test', NULL, 'CAA', 'absent', '[]', '', 0", true},
		{"no host", "'dns', '', '', NULL, 'A', 'exact', " + list(1) + ", '', 0", false},
		{"port", "'dns', '', 'example.test', 53, 'A', 'exact', " + list(1) + ", '', 0", false},
		{"no type", "'dns', '', 'example.test', NULL, '', 'exact', " + list(1) + ", '', 0", false},
		{"unknown type", "'dns', '', 'example.test', NULL, 'SOA', 'exact', " + list(1) + ", '', 0", false},
		{"no mode", "'dns', '', 'example.test', NULL, 'A', '', " + list(1) + ", '', 0", false},
		{"exact without records", "'dns', '', 'example.test', NULL, 'A', 'exact', '[]', '', 0", false},
		{"absent with records", "'dns', '', 'example.test', NULL, 'A', 'absent', " + list(1) + ", '', 0", false},
		{"too many", "'dns', '', 'example.test', NULL, 'A', 'exact', " + list(21) + ", '', 0", false},
		{"domain check", "'dns', '', 'example.test', NULL, 'A', 'exact', " + list(1) + ", '', 1", false},
		{"ping with records", "'ping', '', 'example.test', NULL, '', '', " + list(1) + ", '', 0", false},
		{"http with a server", "'http', 'https://example.test', '', NULL, '', '', '[]', 'ns.example.test', 0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := d.Write(ctx, func(tx *Tx) error {
				return execSQL(ctx, tx, "INSERT INTO sites (id, workspace_id, name, check_ssl, created, updated, "+columns+
					") VALUES ('"+tc.name+"', 'ws', 'n', 0, 1, 1, "+tc.values+")")
			})
			if (err == nil) != tc.ok {
				t.Fatalf("insert ok = %v, want %v (%v)", err == nil, tc.ok, err)
			}
		})
	}
}
