package db

import (
	"path/filepath"
	"testing"
)

// TestS21_MIG_1_StoredRowsKeepTheirValues upgrades rows from before Stage 21: the rebuilt delivery log keeps its rows,
// a workspace may have one page, and the new tables refuse what the hub never writes.
func TestS21_MIG_1_StoredRowsKeepTheirValues(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	const before = 34 // the last migration before 0035_status_pages.sql
	if err := d.migrateTo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);
INSERT INTO maintenance_runs (id, workspace_id, window_id, name, all_objects, start_ms, end_ms) VALUES ('run', 'team', 'w', 'W', 1, 1, 2);
INSERT INTO notifications_log (id, workspace_id, event, state, attempts, sent_ms, title, body, created, updated, ref)
 VALUES ('sent', 'team', 'opened', 'sent', 2, 5, 'Down', '{}', 3, 4, '77');
INSERT INTO notifications_log (id, workspace_id, event, state, next_attempt_ms, title, body, created, updated)
 VALUES ('waiting', 'team', 'resolved', 'pending', 9, 'Up', '{}', 3, 4);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage21")
	if err != nil || result.From != before || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM notifications_log WHERE id='sent' AND event='opened' AND state='sent' AND attempts=2 AND sent_ms=5
 AND title='Down' AND created=3 AND updated=4 AND ref='77' AND report_id IS NULL`: 1,
		"SELECT count(*) FROM notifications_log WHERE id='waiting' AND state='pending' AND next_attempt_ms=9": 1,
		"SELECT count(*) FROM maintenance_runs WHERE id='run' AND public_text=''":                             1,
		"SELECT limit_status_pages FROM workspaces WHERE id='team'":                                           1,
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, query).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d, %v, want %d", query, n, err, want)
		}
	}
	const page = "INSERT INTO status_pages (id, workspace_id, code, slug, title, lang, time_zone, created, updated) VALUES "
	const sending = "INSERT INTO report_sendings (id, workspace_id, schedule_id, first_day, last_day, manual, report, created) VALUES "
	for _, bad := range []string{
		"UPDATE workspaces SET limit_status_pages=11",
		page + "('p', 'team', 'code', 'Shop', 'T', 'en', 'UTC', 1, 1)",
		page + "('p', 'team', 'code', '', 'T', 'en', 'UTC', 1, 1)",
		page + "('p', 'team', 'code', 'shop', 'T', 'de', 'UTC', 1, 1)",
		page + "('p', 'team', 'code', 'shop', 'T', 'en', 'UTC', 1, 1), ('q', 'team', 'code', 'store', 'T', 'en', 'UTC', 1, 1)",
		sending + "('a', 'team', 's', '2026-01-05', '2026-01-11', 0, '{}', 1), ('b', 'team', 's', '2026-01-05', '2026-01-11', 0, '{}', 1)",
	} {
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, bad) }); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
	// Pages may share a name, and "Send now" may repeat a period.
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, page+"('p', 'team', 'one', 'shop', 'T', 'en', 'UTC', 1, 1), ('q', 'team', 'two', 'shop', 'T', 'en', 'UTC', 1, 1);"+sending+"('a', 'team', 's', '2026-01-05', '2026-01-11', 0, '{}', 1), ('b', 'team', 's', '2026-01-05', '2026-01-11', 1, '{}', 1)")
	}); err != nil {
		t.Error(err)
	}
}

// TestS21_MIG_1_APageGetsACode upgrades a page made before its address had a code: the address becomes its name.
func TestS21_MIG_1_APageGetsACode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	const before = 37 // the last migration before 0038_status_page_code.sql
	if err := d.migrateTo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);
INSERT INTO status_pages (id, workspace_id, slug, title, lang, time_zone, created, updated)
 VALUES ('p', 'team', 'shop', 'Shop', 'en', 'UTC', 1, 1), ('q', 'team', 'store', 'Store', 'en', 'UTC', 1, 1);
INSERT INTO status_page_items (page_id, kind, object_id, position) VALUES ('p', 'site', 'a', 0);`)
	}); err != nil {
		t.Fatal(err)
	}
	if result, err := d.Migrate(ctx, dir, "stage21"); err != nil || result.From != before {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	var names, codes, items int
	if err := d.Reader().QueryRowContext(ctx, `SELECT count(DISTINCT slug) FILTER (WHERE slug IN ('shop', 'store')),
 count(DISTINCT code) FILTER (WHERE length(code)=10), (SELECT count(*) FROM status_page_items) FROM status_pages`).
		Scan(&names, &codes, &items); err != nil || names != 2 || codes != 2 || items != 1 {
		t.Errorf("%d names, %d codes, %d items, %v, want 2, 2 and 1", names, codes, items, err)
	}
}

// TestS21_MIG_1_APageKeepsItsLanguage upgrades a page made before the visitor's browser could choose the language.
func TestS21_MIG_1_APageKeepsItsLanguage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	const before = 38 // the last migration before 0039_status_page_auto_language.sql
	if err := d.migrateTo(ctx, before); err != nil {
		t.Fatal(err)
	}
	insert := func(id, lang string) error {
		return d.Write(ctx, func(tx *Tx) error {
			return execSQL(ctx, tx, `INSERT INTO status_pages (id, workspace_id, code, slug, title, lang, time_zone, created, updated)
 VALUES ('`+id+`', 'team', 'code-`+id+`', 'shop', 'Shop', '`+lang+`', 'UTC', 1, 1);`)
		})
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);`)
	}); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "ru"} {
		if err := insert(lang, lang); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := d.Migrate(ctx, dir, "stage21"); err != nil || result.From != before {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	var kept int
	if err := d.Reader().QueryRowContext(ctx, `SELECT count(*) FROM status_pages WHERE lang = id`).Scan(&kept); err != nil || kept != 2 {
		t.Errorf("%d pages kept their language, %v, want 2", kept, err)
	}
	if err := insert("auto", "auto"); err != nil {
		t.Errorf("a page in the visitor's language: %v", err)
	}
	if err := insert("de", "de"); err == nil {
		t.Error("a page in a language Watchet does not have was stored")
	}
}
