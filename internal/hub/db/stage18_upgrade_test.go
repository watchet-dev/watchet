package db

import (
	"path/filepath"
	"testing"
)

// TestS18_MIG_1_TOTPColumnsStartOff upgrades rows from before Stage 18: every account has two-factor sign-in off and
// no workspace requires it.
func TestS18_MIG_1_TOTPColumnsStartOff(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	const before = 16 // the last migration before 0017_totp.sql
	if err := d.migrateTo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO users (id, email, password_hash, name, created, updated) VALUES ('user', 'user@test.local', '$argon2id$x', 'User', 1, 1);
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage18")
	if err != nil || result.From != before || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"users WHERE id='user' AND totp_secret='' AND totp_since IS NULL AND totp_step=0",
		"workspaces WHERE id='team' AND totp_required=0",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
	for _, bad := range []string{
		"UPDATE workspaces SET totp_required = 2",
		"INSERT INTO totp_recovery_codes (user_id, hash) VALUES ('user', x'00')",
		"INSERT INTO totp_recovery_codes (user_id, hash) VALUES ('nobody', zeroblob(32))",
	} {
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, bad) }); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}
