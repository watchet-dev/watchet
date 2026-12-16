package db

import (
	"path/filepath"
	"testing"
)

// TestS6_MIG_1_S6_OWN_1_WorkspaceAccessBackfill upgrades real-shaped Stage 5 rows: every developer keeps every key, the
// earliest developer of each workspace becomes its owner, open hub admin invites are revoked with an audit entry,
// accepted ones stay as history, and workspace invites keep working.
func TestS6_MIG_1_S6_OWN_1_WorkspaceAccessBackfill(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO users (id, email, password_hash, name, created, updated) VALUES
 ('first', 'first@example.test', '$argon2id$fixture', 'First', 1, 1),
 ('second', 'second@example.test', '$argon2id$fixture', 'Second', 1, 1),
 ('watcher', 'watcher@example.test', '$argon2id$fixture', 'Watcher', 1, 1);
INSERT INTO workspaces (id, name, slug, created, updated) VALUES
 ('team', 'Team', 'team', 1, 1), ('quiet', 'Quiet', 'quiet', 1, 1), ('tie', 'Tie', 'tie', 1, 1);
INSERT INTO workspace_members VALUES
 ('team', 'second', 'developer', 5, 5), ('team', 'first', 'developer', 3, 3), ('team', 'watcher', 'observer', 1, 1),
 ('quiet', 'watcher', 'observer', 1, 1),
 ('tie', 'second', 'developer', 4, 4), ('tie', 'first', 'developer', 4, 4);
INSERT INTO invites (id, workspace_id, email, role, token_hash, created_by, created_ms, expires_ms, accepted_ms, accepted_by) VALUES
 ('open-dev', 'team', 'dev@example.test', 'developer', randomblob(32), 'first', 1, 9999999999999, NULL, NULL),
 ('open-admin', NULL, 'admin@example.test', 'admin', randomblob(32), 'first', 1, 9999999999999, NULL, NULL),
 ('used-admin', NULL, 'second@example.test', 'admin', randomblob(32), 'first', 1, 9999999999999, 2, 'second');`)
	}); err != nil {
		t.Fatal(err)
	}
	// Stop at Stage 6: later migrations grant later permission keys (S10-PERM-1).
	if err := d.migrateTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	inviteKeys := `["members.remove","members.manage","invites.manage","servers.manage","servers.commands","sites.manage","errors.projects","errors.triage","alerts.manage","backups.manage"]`
	all := `["members.remove","members.manage","invites.manage","servers.manage","servers.commands","sites.manage","errors.projects","errors.triage","alerts.manage","backups.manage","backups.restore"]`
	for _, where := range []string{
		"workspace_members WHERE workspace_id='team' AND user_id='first' AND role='owner' AND permissions='[]'",
		"workspace_members WHERE workspace_id='team' AND user_id='second' AND role='developer' AND permissions='" + all + "'",
		"workspace_members WHERE workspace_id='team' AND user_id='watcher' AND role='observer' AND permissions='[]'",
		"workspace_members WHERE workspace_id='quiet' AND role='observer'",
		"workspace_members WHERE workspace_id='tie' AND user_id='first' AND role='owner'",
		"workspace_members WHERE workspace_id='tie' AND user_id='second' AND role='developer'",
		"invites WHERE id='open-dev' AND kind='workspace' AND revoked_ms IS NULL AND permissions='" + inviteKeys + "'",
		"invites WHERE id='open-admin' AND kind='hub_admin_legacy' AND revoked_ms IS NOT NULL",
		"invites WHERE id='used-admin' AND kind='hub_admin_legacy' AND accepted_ms=2 AND revoked_ms IS NULL",
		"audit_log WHERE action='invite.revoke' AND actor='system' AND target_id='open-admin' AND json_extract(meta, '$.reason')='hub_admin_invite_removed'",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
	var owners int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM workspace_members WHERE workspace_id='quiet' AND role='owner'").Scan(&owners); err != nil || owners != 0 {
		t.Errorf("a workspace without developers got %d owners, %v", owners, err)
	}
	// S6-OWN-1: the database holds one owner per workspace.
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "UPDATE workspace_members SET role='owner', permissions='[]' WHERE workspace_id='team' AND user_id='second'")
	}); err == nil {
		t.Fatal("a second owner was stored")
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO invites (id, kind, workspace_id, email, role, token_hash, created_by, created_ms, expires_ms) VALUES ('x', 'workspace', NULL, 'x@example.test', 'admin', randomblob(32), 'first', 1, 2)")
	}); err == nil {
		t.Fatal("an admin invite was stored")
	}
	if _, err := d.Migrate(ctx, dir, "stage6"); err != nil {
		t.Fatal(err)
	}
	assertGoldenSchema(ctx, t, d.Reader())
}
