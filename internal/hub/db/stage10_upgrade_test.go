package db

import (
	"path/filepath"
	"testing"
)

// TestS10_PERM_1_HeartbeatsPermissionBackfill upgrades Stage 6 rows: developers and open developer invites that may
// manage sites may manage heartbeats too, right after sites.manage; nobody else gains the key.
func TestS10_PERM_1_HeartbeatsPermissionBackfill(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 14); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO users (id, email, password_hash, name, created, updated) VALUES
 ('owner', 'owner@example.test', '$argon2id$fixture', 'Owner', 1, 1),
 ('sites', 'sites@example.test', '$argon2id$fixture', 'Sites', 1, 1),
 ('other', 'other@example.test', '$argon2id$fixture', 'Other', 1, 1),
 ('watcher', 'watcher@example.test', '$argon2id$fixture', 'Watcher', 1, 1);
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);
INSERT INTO workspace_members (workspace_id, user_id, role, permissions, created, updated) VALUES
 ('team', 'owner', 'owner', '[]', 1, 1),
 ('team', 'sites', 'developer', '["servers.manage","sites.manage","errors.triage"]', 1, 1),
 ('team', 'other', 'developer', '["servers.manage"]', 1, 1),
 ('team', 'watcher', 'observer', '[]', 1, 1);
INSERT INTO invites (id, kind, workspace_id, email, role, permissions, token_hash, created_by, created_ms, expires_ms,
                     accepted_ms, accepted_by, revoked_ms) VALUES
 ('open', 'workspace', 'team', 'open@example.test', 'developer', '["sites.manage"]', randomblob(32), 'owner', 1, 9999999999999, NULL, NULL, NULL),
 ('used', 'workspace', 'team', 'other@example.test', 'developer', '["sites.manage"]', randomblob(32), 'owner', 1, 9999999999999, 2, 'other', NULL),
 ('plain', 'workspace', 'team', 'plain@example.test', 'developer', '["alerts.manage"]', randomblob(32), 'owner', 1, 9999999999999, NULL, NULL, NULL);`)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Migrate(ctx, dir, "stage10"); err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]string{
		"workspace_members WHERE user_id='owner'":   `[]`,
		"workspace_members WHERE user_id='sites'":   `["servers.manage","sites.manage","heartbeats.manage","errors.triage"]`,
		"workspace_members WHERE user_id='other'":   `["servers.manage"]`,
		"workspace_members WHERE user_id='watcher'": `[]`,
		"invites WHERE id='open'":                   `["sites.manage","heartbeats.manage"]`,
		"invites WHERE id='used'":                   `["sites.manage"]`,
		"invites WHERE id='plain'":                  `["alerts.manage"]`,
	} {
		var got string
		if err := d.Reader().QueryRowContext(ctx, "SELECT permissions FROM "+where).Scan(&got); err != nil || got != want {
			t.Errorf("%s: permissions = %s, %v; want %s", where, got, err, want)
		}
	}
	var limit int
	if err := d.Reader().QueryRowContext(ctx, "SELECT limit_heartbeats FROM workspaces WHERE id='team'").Scan(&limit); err != nil || limit != 20 {
		t.Errorf("heartbeats quota = %d, %v", limit, err)
	}
}
