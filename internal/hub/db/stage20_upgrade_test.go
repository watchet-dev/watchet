package db

import (
	"path/filepath"
	"testing"
)

// TestS20_MIG_1_StoredHoursHaveNoMaintenance upgrades rows from before Stage 20: stored uptime hours keep their
// figures with no maintenance in them, and the new tables refuse what the hub never writes.
func TestS20_MIG_1_StoredHoursHaveNoMaintenance(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	const before = 31 // the last migration before 0032_maintenance_windows.sql
	if err := d.migrateTo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);
INSERT INTO sites (id, workspace_id, name, url, check_ssl, created, updated) VALUES ('site', 'team', 'Site', 'https://example.test', 1, 1, 1);
INSERT INTO site_checks_1h (site_id, ts, checks, fails, avg_ms, p95_ms, max_ms, down_s, paused_s, unknown_s)
 VALUES ('site', 3600, 60, 5, 100, 200, 300, 300, 0, 60);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage20")
	if err != nil || result.From != before || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	var n int
	if err := d.Reader().QueryRowContext(ctx, `SELECT count(*) FROM site_checks_1h
 WHERE site_id='site' AND ts=3600 AND checks=60 AND down_s=300 AND unknown_s=60 AND maint_s=0`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the stored hour: count=%d, %v", n, err)
	}
	const window = `INSERT INTO maintenance_windows (id, workspace_id, name, repeat, start_local, time_zone, duration_min, all_objects, created, updated)
 VALUES ('w', 'team', 'W', `
	for _, bad := range []string{
		window + "'yearly', '2026-01-01T03:00', 'UTC', 60, 1, 1, 1)",
		window + "'daily', '2026-01-01', 'UTC', 60, 1, 1, 1)",
		window + "'daily', '2026-01-01T03:00', 'UTC', 10081, 1, 1, 1)",
		`INSERT INTO maintenance_runs (id, workspace_id, window_id, name, all_objects, start_ms, end_ms) VALUES ('r', 'team', 'w', 'W', 1, 2, 1)`,
		"UPDATE site_checks_1h SET maint_s = 3601",
	} {
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, bad) }); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}
