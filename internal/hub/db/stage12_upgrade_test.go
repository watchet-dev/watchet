package db

import (
	"path/filepath"
	"testing"
)

// TestS12_MIG_1_DomainCheckOnForExistingRows upgrades Stage 6 rows: every site and standalone target checks its
// domain, an automatic target follows its sites, and nothing is evaluated yet.
func TestS12_MIG_1_DomainCheckOnForExistingRows(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 13); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);
INSERT INTO sites (id, workspace_id, name, url, check_ssl, created, updated) VALUES
 ('secure', 'team', 'Secure', 'https://www.example.com', 1, 1, 1),
 ('plain', 'team', 'Plain', 'http://example.org', 0, 1, 1);
INSERT INTO ssl_targets (id, workspace_id, host, auto_created, created, updated) VALUES
 ('auto', 'team', 'www.example.com', 1, 1, 1), ('own', 'team', 'example.net', 0, 1, 1);
INSERT INTO ssl_target_sites (ssl_target_id, site_id) VALUES ('auto', 'secure');`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage12")
	if err != nil || result.From != 13 || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"sites WHERE id='secure' AND check_domain=1",
		"sites WHERE id='plain' AND check_domain=1",
		"ssl_targets WHERE id='auto' AND check_domain=0 AND domain='' AND domain_error='' AND domain_checked_ms IS NULL",
		"ssl_targets WHERE id='own' AND check_domain=1 AND domain_expires_ms IS NULL AND domain_checked_ms IS NULL",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO domain_lookups (name, state, checked_ms, next_ms) VALUES ('example.com', 'pending', 1, 1)")
	}); err == nil {
		t.Error("a pending lookup without an error was stored")
	}
}
