package db

import (
	"path/filepath"
	"testing"
)

// TestS9_CH_1_ExistingChannelsReadEnglishUTC upgrades a channel created before channels had a language and a time
// zone, and the settings row, which starts without a hub bot.
func TestS9_CH_1_ExistingChannelsReadEnglishUTC(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `INSERT INTO notification_channels (id, name, type, config, created, updated)
			VALUES ('old', 'Old', 'telegram', 'v1:fixture', 1, 1)`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage9")
	if err != nil || result.From != 12 || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"notification_channels WHERE id = 'old' AND lang = 'en' AND tz = 'UTC'",
		"settings WHERE telegram_bot_token = '' AND telegram_bot_username = ''",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
}
