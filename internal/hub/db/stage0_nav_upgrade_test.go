package db

import (
	"path/filepath"
	"testing"
)

// TestS0_NAV_3_AccountsStartWithTheStandardMenu upgrades an account from before the menu was stored.
func TestS0_NAV_3_AccountsStartWithTheStandardMenu(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 35); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `INSERT INTO users (id, email, name, password_hash, tz, lang, totp_since, totp_secret, created, updated)
			VALUES ('ann', 'ann@example.com', 'Ann', '$argon2id$fixture', 'Asia/Tbilisi', 'ru', 5, 'v1:fixture', 1, 2);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "nav")
	if err != nil || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	var n int
	if err := d.Reader().QueryRowContext(ctx, `SELECT count(*) FROM users WHERE id = 'ann' AND nav = '{}' AND name = 'Ann'
		AND tz = 'Asia/Tbilisi' AND lang = 'ru' AND totp_since = 5 AND totp_secret = 'v1:fixture' AND created = 1 AND updated = 2`).Scan(&n); err != nil || n != 1 {
		t.Errorf("account after the upgrade: count=%d, %v", n, err)
	}
	for _, bad := range []string{"UPDATE users SET nav = '[]'", "UPDATE users SET nav = 'x'"} {
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, bad) }); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}
