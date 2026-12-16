package db

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestS11_MIG_1_SiteTypesUpgrade upgrades Stage 10 and 12 site rows with every child table filled: each site becomes an
// HTTP check with all its values, and its state, history, rollups, certificate link and incidents stay attached.
func TestS11_MIG_1_SiteTypesUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 15); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1);
INSERT INTO sites (id, workspace_id, name, url, method, body, headers, interval_s, timeout_ms, expected_status,
                   keyword, keyword_mode, follow_redirects, tls_skip_verify, tags, fail_threshold, latency_threshold_ms,
                   check_ssl, check_domain, paused, muted_until_ms, config_rev, created, updated) VALUES
 ('api', 'ws', 'API', 'https://api.example.test/health', 'POST', '{"ping":1}', 'sealed-envelope', 120, 5000, '200,204',
  'ok', 'not_contains', 0, 0, '["prod","eu"]', 3, 800, 1, 1, 0, 99999, 7, 2, 3),
 ('old', 'ws', 'Old', 'http://old.example.test', 'HEAD', '', '', 60, 10000, '200-399', '', 'contains', 1, 1, '[]', 2,
  0, 0, 0, 1, NULL, 1, 4, 5);
INSERT INTO site_state (site_id, status, status_since_ms, consecutive_fails, last_check_ms, last_ok, last_latency_ms,
                        last_status_code, last_error) VALUES
 ('api', 'down', 10, 3, 11, 0, 40, 503, 'status 503'), ('old', 'paused', 12, 0, NULL, NULL, NULL, NULL, '');
INSERT INTO site_status_log (site_id, ts_ms, status) VALUES ('api', 1, 'up'), ('api', 10, 'down'), ('old', 12, 'paused');
INSERT INTO site_checks (site_id, ts_ms, trigger, interval_s, ok, status_code, latency_ms, error) VALUES
 ('api', 11, 0, 120, 0, 503, 40, 'status 503');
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
	result, err := d.Migrate(ctx, dir, "stage11")
	if err != nil || result.From != 15 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		`sites WHERE id='api' AND workspace_id='ws' AND type='http' AND host='' AND port IS NULL AND name='API'
			AND url='https://api.example.test/health' AND method='POST' AND body='{"ping":1}' AND headers='sealed-envelope'
			AND interval_s=120 AND timeout_ms=5000 AND expected_status='200,204' AND keyword='ok'
			AND keyword_mode='not_contains' AND follow_redirects=0 AND tls_skip_verify=0 AND tags='["prod","eu"]'
			AND fail_threshold=3 AND latency_threshold_ms=800 AND check_ssl=1 AND check_domain=1 AND paused=0
			AND muted_until_ms=99999
			AND config_rev=7 AND created=2 AND updated=3`,
		`sites WHERE id='old' AND type='http' AND method='HEAD' AND tls_skip_verify=1 AND check_domain=0 AND paused=1
			AND muted_until_ms IS NULL AND created=4 AND updated=5`,
		"site_state WHERE site_id='api' AND status='down' AND consecutive_fails=3 AND last_status_code=503",
		"site_state WHERE site_id='old' AND status='paused'",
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
	var logged int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM site_status_log").Scan(&logged); err != nil || logged != 3 {
		t.Errorf("status log rows = %d, %v", logged, err)
	}
	var violations int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&violations); err != nil || violations != 0 {
		t.Fatalf("foreign key check = %d, %v", violations, err)
	}
	// The child tables still reference sites and still cascade.
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "DELETE FROM ssl_target_sites; DELETE FROM sites WHERE id='api'")
	}); err != nil {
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

func TestS11_MIG_2_SiteTypeConstraints(t *testing.T) {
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
	const insert = "INSERT INTO sites (id, workspace_id, type, name, url, host, port, check_ssl, created, updated, " +
		"check_domain"
	for _, tc := range []struct {
		name, columns, values string
		ok                    bool
	}{
		{"http", "", "'http', 'n', 'https://example.test', '', NULL, 0, 1, 1, 0", true},
		{"tcp", "", "'tcp', 'n', '', 'db.example.test', 5432, 0, 1, 1, 0", true},
		{"ping", "", "'ping', 'n', '', '192.0.2.1', NULL, 0, 1, 1, 0", true},
		{"http without url", "", "'http', 'n', '', '', NULL, 0, 1, 1, 0", false},
		{"http with host", "", "'http', 'n', 'https://example.test', 'example.test', NULL, 0, 1, 1, 0", false},
		{"tcp without port", "", "'tcp', 'n', '', 'db.example.test', NULL, 0, 1, 1, 0", false},
		{"tcp with url", "", "'tcp', 'n', 'https://example.test', 'db.example.test', 5432, 0, 1, 1, 0", false},
		{"tcp port zero", "", "'tcp', 'n', '', 'db.example.test', 0, 0, 1, 1, 0", false},
		{"tcp port too big", "", "'tcp', 'n', '', 'db.example.test', 65536, 0, 1, 1, 0", false},
		{"ping with port", "", "'ping', 'n', '', 'router.example.test', 7, 0, 1, 1, 0", false},
		{"ping without host", "", "'ping', 'n', '', '', NULL, 0, 1, 1, 0", false},
		{"upper-case host", "", "'ping', 'n', '', 'Router.example.test', NULL, 0, 1, 1, 0", false},
		{"unknown type", "", "'udp', 'n', '', 'router.example.test', NULL, 0, 1, 1, 0", false},
		{"http with domain check", "", "'http', 'n', 'https://example.test', '', NULL, 0, 1, 1, 1", true},
		{"tcp with domain check", "", "'tcp', 'n', '', 'db.example.test', 443, 0, 1, 1, 1", false},
		{"tcp with ssl", "", "'tcp', 'n', '', 'db.example.test', 443, 1, 1, 1, 0", false},
		{"tcp with method", ", method", "'tcp', 'n', '', 'db.example.test', 443, 0, 1, 1, 0, 'HEAD'", false},
		{"ping with headers", ", headers", "'ping', 'n', '', 'router.example.test', NULL, 0, 1, 1, 0, 'x'", false},
		{"tcp with keyword", ", keyword", "'tcp', 'n', '', 'db.example.test', 443, 0, 1, 1, 0, 'x'", false},
		{"ping with tls skip", ", tls_skip_verify", "'ping', 'n', '', 'router.example.test', NULL, 0, 1, 1, 0, 1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := strings.ReplaceAll(tc.name, " ", "-")
			err := d.Write(ctx, func(tx *Tx) error {
				return execSQL(ctx, tx, insert+tc.columns+") VALUES ('"+id+"', 'ws', "+tc.values+")")
			})
			if (err == nil) != tc.ok {
				t.Fatalf("insert ok = %v, want %v", err == nil, tc.ok)
			}
		})
	}
}
