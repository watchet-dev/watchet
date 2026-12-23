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
	const page = "INSERT INTO status_pages (id, workspace_id, slug, title, lang, time_zone, created, updated) VALUES "
	const sending = "INSERT INTO report_sendings (id, workspace_id, schedule_id, first_day, last_day, manual, report, created) VALUES "
	for _, bad := range []string{
		"UPDATE workspaces SET limit_status_pages=11",
		page + "('p', 'team', 'Shop', 'T', 'en', 'UTC', 1, 1)",
		page + "('p', 'team', 'shop', 'T', 'de', 'UTC', 1, 1)",
		page + "('p', 'team', 'shop', 'T', 'en', 'UTC', 1, 1), ('q', 'team', 'shop', 'T', 'en', 'UTC', 1, 1)",
		sending + "('a', 'team', 's', '2026-01-05', '2026-01-11', 0, '{}', 1), ('b', 'team', 's', '2026-01-05', '2026-01-11', 0, '{}', 1)",
	} {
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, bad) }); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
	// "Send now" may repeat a period.
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, sending+"('a', 'team', 's', '2026-01-05', '2026-01-11', 0, '{}', 1), ('b', 'team', 's', '2026-01-05', '2026-01-11', 1, '{}', 1)")
	}); err != nil {
		t.Error(err)
	}
}
