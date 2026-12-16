package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS1_DB_7_BlockAUpgrade(t *testing.T) {
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stage0_upgrade.sql", "stage1a_upgrade.sql"} {
		fixture, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, string(fixture)) }); err != nil {
			t.Fatal(err)
		}
	}
	result, err := d.Migrate(ctx, dir, "stage1b")
	if err != nil || result.From != 5 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"users WHERE id='user'", "sessions WHERE id='session'", "counters WHERE name='seed' AND value=42",
		"settings WHERE public_url='https://seed.example.test' AND retention_commands_d=30 AND agent_min_version=''",
		"workspaces WHERE id='workspace' AND limit_servers=10", "workspace_members WHERE user_id='user'",
		"invites WHERE id='invite'", "audit_log WHERE action='fixture.seed'", "notification_channels WHERE id='seed'",
		"alert_rules WHERE id='seed'", "alert_rule_channels WHERE rule_id='seed'", "incidents WHERE id='seed'",
		"notifications_log WHERE id='seed'", "maintenance_state WHERE task='seed'",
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

func TestS1_DB_10_AgentConstraints(t *testing.T) {
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	fixture := `INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('one','One','one',1,1),('two','Two','two',1,1);
 INSERT INTO servers(id,workspace_id,name,token_hash,token_prefix,created,updated) VALUES ('s','one','Server',zeroblob(32),'wta_12345678',1,1),('t','two','Two',NULL,'',1,1);`
	if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, fixture) }); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, query, want string }{
		{"duplicate token", "UPDATE servers SET token_hash=zeroblob(32), token_prefix='wta_12345678' WHERE id='t'", "UNIQUE constraint"},
		{"missing expiry", "UPDATE servers SET enroll_code_hash=zeroblob(32) WHERE id='s'", "CHECK constraint"},
		{"connected without session", "UPDATE servers SET connected=1 WHERE id='s'", "CHECK constraint"},
		{"workspace immutable", "UPDATE servers SET workspace_id='two' WHERE id='s'", "server workspace is immutable"},
		{"expiry without redelivery", "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created,until_ms) VALUES ('01ARZ3NDEKTSV4RRFFQ69G5FAV','s','agent.info','pending',30,1,2)", "CHECK constraint"},
		{"final without timestamp", "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created) VALUES ('01ARZ3NDEKTSV4RRFFQ69G5FAV','s','agent.info','done',30,1)", "CHECK constraint"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, c.query) })
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want %s, got %v", c.want, err)
			}
		})
	}
}
