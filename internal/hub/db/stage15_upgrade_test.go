package db

import (
	"path/filepath"
	"testing"
)

// TestS15_LIM_3_ExistingRowsGetEmailDefaults upgrades a Stage 14 workspace and the settings row: the workspace
// gets the default email limit, the hub its daily limit, and SMTP starts unset.
func TestS15_LIM_3_ExistingRowsGetEmailDefaults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 18); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1)")
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage15")
	if err != nil || result.From != 18 || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"workspaces WHERE id = 'team' AND limit_emails_day = 100",
		"settings WHERE smtp_host = '' AND smtp_port = 587 AND smtp_security = 'starttls' AND smtp_user = ''" +
			" AND smtp_password = '' AND smtp_from = '' AND email_daily_limit = 300",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
}
