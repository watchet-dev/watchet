package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS2_DB_1_BlockBUpgrade(t *testing.T) {
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stage0_upgrade.sql", "stage1a_upgrade.sql", "stage1b_upgrade.sql"} {
		fixture, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, string(fixture)) }); err != nil {
			t.Fatal(err)
		}
	}
	result, err := d.Migrate(ctx, dir, "stage2")
	if err != nil || result.From != 6 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"users WHERE id='user'", "sessions WHERE id='session'", "counters WHERE name='seed' AND value=42",
		"settings WHERE public_url='https://seed.example.test' AND retention_commands_d=30 AND agent_min_version=''",
		"workspaces WHERE id='workspace' AND limit_servers=10 AND limit_sites=20 AND limit_ssl_targets=20", "workspace_members WHERE user_id='user'",
		"invites WHERE id='invite'", "audit_log WHERE action='fixture.seed'", "notification_channels WHERE id='seed'",
		"alert_rules WHERE id='seed'", "alert_rule_channels WHERE rule_id='seed'", "incidents WHERE id='seed'",
		"notifications_log WHERE id='seed'", "maintenance_state WHERE task='seed'",
		"servers WHERE id='fixture-server' AND workspace_id='workspace'", "agent_commands WHERE id='01ARZ3NDEKTSV4RRFFQ69G5FAV'",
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
	assertGoldenSchema(ctx, t, d.Reader())
}

func TestS2_DB_6_SiteConstraints(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('ws','Workspace','ws',1,1);
INSERT INTO sites(id,workspace_id,name,url,check_ssl,created,updated) VALUES ('s','ws','Site','https://example.test',1,1,1);
INSERT INTO ssl_targets(id,workspace_id,host,auto_created,created,updated) VALUES ('a','ws','example.test',1,1,1),('b','ws','other.test',0,1,1);
INSERT INTO ssl_target_sites VALUES ('a','s');`)
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, stmt, constraint string }{
		{"timeout overlap", "UPDATE sites SET interval_s=30,timeout_ms=30000", "CHECK"},
		{"GET body", "UPDATE sites SET body='unexpected'", "CHECK"},
		{"HEAD keyword", "UPDATE sites SET method='HEAD',keyword='unexpected'", "CHECK"},
		{"HTTP SSL", "UPDATE sites SET url='http://example.test'", "CHECK"},
		{"insecure SSL", "UPDATE sites SET tls_skip_verify=1", "CHECK"},
		{"duplicate origin", "UPDATE ssl_targets SET host='example.test' WHERE id='b'", "UNIQUE"},
		{"multiple links", "INSERT INTO ssl_target_sites VALUES ('b','s')", "UNIQUE"},
		{"muted auto target", "UPDATE ssl_targets SET muted_until_ms=1000 WHERE id='a'", "CHECK"},
		{"overfull rollup", "INSERT INTO site_checks_1h (site_id,ts,checks,fails,avg_ms,p95_ms,max_ms,down_s,paused_s,unknown_s) VALUES ('s',0,0,0,0,0,0,3600,1,0)", "CHECK"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, tc.stmt) })
			if err == nil || !strings.Contains(err.Error(), tc.constraint+" constraint") {
				t.Fatalf("expected %s constraint error, got %v", tc.constraint, err)
			}
		})
	}
}
