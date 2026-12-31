package db

import (
	"path/filepath"
	"testing"
)

// TestS26_MIG_1_APITokensUpgrade upgrades a hub with an audit log: older entries name no token.
func TestS26_MIG_1_APITokensUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migratedDB(t, filepath.Join(dir, "watchet.db"), 54)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1);
INSERT INTO users (id, email, password_hash, name, created, updated) VALUES ('u', 'u@example.test', '$argon2id$x', 'U', 1, 1);
INSERT INTO workspace_members (workspace_id, user_id, role, created, updated) VALUES ('ws', 'u', 'owner', 1, 1);
INSERT INTO audit_log (ts_ms, actor, workspace_id, action, target_type, target_id) VALUES (5, 'u', 'ws', 'site.create', 'site', 's');`)
	}); err != nil {
		t.Fatal(err)
	}
	if result, err := d.Migrate(ctx, dir, "stage26"); err != nil || result.From != 54 || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	var kept, tokens int
	if err := d.Reader().QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM audit_log WHERE ts_ms = 5 AND action = 'site.create' AND token_name = ''),
		(SELECT count(*) FROM api_tokens)`).Scan(&kept, &tokens); err != nil || kept != 1 || tokens != 0 {
		t.Fatalf("kept %d entries, %d tokens, %v", kept, tokens, err)
	}
	// A token goes with the membership it belongs to.
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO api_tokens (id, workspace_id, user_id, name, token_hash, permissions, can_delete, created_ms)
VALUES ('t', 'ws', 'u', 'script', zeroblob(32), '[]', 0, 6);
DELETE FROM workspace_members;`)
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM api_tokens").Scan(&tokens); err != nil || tokens != 0 {
		t.Fatalf("%d tokens left, %v", tokens, err)
	}
}
