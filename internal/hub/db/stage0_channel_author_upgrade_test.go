package db

import (
	"path/filepath"
	"testing"
)

// TestS0_MEM_6_ChannelAuthorsComeFromTheAuditLog upgrades channels added before their author was stored: the audit
// log names a user, somebody who is no user, or nobody.
func TestS0_MEM_6_ChannelAuthorsComeFromTheAuditLog(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 26); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
			INSERT INTO users (id, email, name, password_hash, created, updated) VALUES ('ann', 'ann@example.com', 'Ann', '$argon2id$fixture', 1, 1);
			INSERT INTO workspaces (id, slug, name, created, updated) VALUES ('w', 'ops', 'W', 1, 1);
			INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated) VALUES
				('hers', 'w', 'Hers', 'telegram', 'v1:fixture', 1, 1), ('hub', NULL, 'Hub', 'telegram', 'v1:fixture', 1, 1),
				('gone', 'w', 'Gone', 'telegram', 'v1:fixture', 1, 1), ('pruned', 'w', 'Pruned', 'telegram', 'v1:fixture', 1, 1);
			INSERT INTO audit_log (ts_ms, actor, workspace_id, action, target_type, target_id) VALUES
				(1, 'ann', 'w', 'channel.create', 'channel', 'hers'), (1, 'ann', NULL, 'channel.create', 'channel', 'hub'),
				(1, 'cli', 'w', 'channel.create', 'channel', 'gone'), (2, 'ann', 'w', 'channel.update', 'channel', 'pruned');`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "channel-author")
	if err != nil || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for id, want := range map[string]string{"hers": "ann", "hub": "ann", "gone": "", "pruned": ""} {
		var got string
		err := d.Reader().QueryRowContext(ctx, "SELECT coalesce(created_by, '') FROM notification_channels WHERE id = ?", id).Scan(&got)
		if err != nil || got != want {
			t.Errorf("author of %s = %q, %v; want %q", id, got, err, want)
		}
	}
}
