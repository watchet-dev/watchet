package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS1_DB_1_Stage0Upgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("testdata/stage0_upgrade.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, string(fixture)) }); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage1")
	if err != nil || result.From != 4 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, query := range []string{
		"SELECT count(*) FROM users WHERE id = 'user' AND name = 'Seed'",
		"SELECT count(*) FROM sessions WHERE id = 'session' AND user_id = 'user'",
		"SELECT count(*) FROM settings WHERE public_url = 'https://seed.example.test' AND retention_notifications_d = 90 AND netcheck_targets = '1.1.1.1:443,8.8.8.8:443,9.9.9.9:443'",
		"SELECT count(*) FROM counters WHERE name = 'seed' AND value = 42",
		"SELECT count(*) FROM workspaces WHERE id = 'workspace' AND allow_private_targets = 0 AND limit_channels = 10 AND purged_ms IS NULL",
		"SELECT count(*) FROM workspace_members WHERE workspace_id = 'workspace' AND user_id = 'user'",
		"SELECT count(*) FROM invites WHERE id = 'invite' AND created_by = 'user'",
		"SELECT count(*) FROM audit_log WHERE workspace_id = 'workspace' AND action = 'fixture.seed'",
	} {
		var count int
		if err := d.Reader().QueryRowContext(ctx, query).Scan(&count); err != nil || count != 1 {
			t.Errorf("%s: count = %d, err = %v", query, count, err)
		}
	}
	rows, err := d.Reader().QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("foreign key check returned rows or error: %v", rows.Err())
	}
}

func TestS1_DB_6_Constraints(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	const incident = "INSERT INTO incidents (id, source_type, source_id, kind, severity, state, dedupe_key, url, started_ms, last_seen_ms, created, updated) VALUES "
	const rule = "INSERT INTO alert_rules (id, name, kind, target_type, created, updated) VALUES "
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, incident+"('open', 'hub', 'hub', 'hub_health', 'critical', 'open', 'key', '/admin/system', 1, 1, 1, 1);"+
			rule+"('seed', 'Hub health', 'hub_health', 'hub', 1, 1);")
	}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, statement, want string }{
		{"unique open", incident + "('duplicate', 'hub', 'hub', 'hub_health', 'critical', 'open', 'key', '/admin/system', 1, 1, 1, 1)", "UNIQUE constraint"},
		{"hub workspace", "UPDATE incidents SET workspace_id = 'workspace' WHERE id = 'open'", "CHECK constraint"},
		{"resolved time", "UPDATE incidents SET state = 'resolved' WHERE id = 'open'", "CHECK constraint"},
		{"pending time", "INSERT INTO notifications_log (id, event, state, title, body, created, updated) VALUES ('row', 'opened', 'pending', 'Open', '{}', 1, 1)", "CHECK constraint"},
		{"unique rule", rule + "('duplicate', 'Hub health', 'hub_health', 'hub', 1, 1)", "UNIQUE constraint"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, tt.statement) })
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %s, got %v", tt.want, err)
			}
		})
	}
}
