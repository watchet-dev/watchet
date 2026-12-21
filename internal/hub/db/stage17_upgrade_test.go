package db

import (
	"path/filepath"
	"testing"
)

// TestS17_MIG_1_GroupsClearOnDelete upgrades rows made before 0018: every item starts without a group, takes
// one, and is left without it when the group is deleted.
func TestS17_MIG_1_GroupsClearOnDelete(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 17); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);
INSERT INTO sites (id, workspace_id, name, url, check_ssl, created, updated) VALUES ('site', 'team', 'Site', 'https://example.com', 1, 1, 1);
INSERT INTO ssl_targets (id, workspace_id, host, auto_created, created, updated) VALUES ('cert', 'team', 'example.net', 0, 1, 1);
INSERT INTO servers (id, workspace_id, name, created, updated) VALUES ('srv', 'team', 'Server', 1, 1);
INSERT INTO heartbeats (id, workspace_id, name, schedule_kind, period_s, grace_s, token_hash, token, status,
 status_since_ms, anchor_ms, created, updated)
 VALUES ('beat', 'team', 'Beat', 'period', 60, 60, zeroblob(32), 'sealed', 'new', 1, 1, 1, 1);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage17")
	if err != nil || result.From != 17 || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	tables := []string{"sites", "ssl_targets", "servers", "heartbeats"}
	count := func(where string) int {
		t.Helper()
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, table := range tables {
		if n := count(table + " WHERE group_id IS NULL"); n != 1 {
			t.Errorf("%s without a group = %d, want 1", table, n)
		}
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		statements := `INSERT INTO item_groups (id, workspace_id, name, created, updated) VALUES ('g', 'team', 'Client X', 1, 1);`
		for _, table := range tables {
			statements += "UPDATE " + table + " SET group_id='g';"
		}
		return execSQL(ctx, tx, statements)
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `DELETE FROM item_groups WHERE id='g'`)
	}); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if n := count(table + " WHERE group_id IS NULL"); n != 1 {
			t.Errorf("%s after the group was deleted: %d without a group, want 1", table, n)
		}
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `INSERT INTO item_groups (id, workspace_id, name, created, updated) VALUES ('h', 'team', '', 1, 1)`)
	}); err == nil {
		t.Error("a group without a name was stored")
	}
}
