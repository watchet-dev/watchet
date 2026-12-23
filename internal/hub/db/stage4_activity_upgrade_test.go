package db

import (
	"path/filepath"
	"testing"
)

// TestS4_DB_7_ProjectActivityFromIssues upgrades projects from before migration 0030: their hourly counts and last
// event come from the issues they still have.
func TestS4_DB_7_ProjectActivityFromIssues(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	const before = 29 // the last migration before 0030_error_project_activity.sql
	if err := d.migrateTo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);
INSERT INTO error_projects (id, workspace_id, int_id, name, public_key, user_hash_key, created, updated) VALUES
	('busy', 'team', 1, 'Busy', printf('%032d', 1), 'x', 1, 1), ('quiet', 'team', 2, 'Quiet', printf('%032d', 2), 'x', 1, 1);
INSERT INTO error_issues (id, project_id, fingerprint, title, level, platform, first_seen_ms, last_seen_ms, last_received_ms, created, updated) VALUES
	('a', 'busy', printf('%064d', 1), 'A', 'error', 'other', 1, 9000000, 7200500, 1, 1),
	('b', 'busy', printf('%064d', 2), 'B', 'error', 'other', 1, 1, 3600500, 1, 1);
INSERT INTO error_counts_1h (issue_id, ts, n) VALUES ('a', 3600, 2), ('a', 7200, 1), ('b', 3600, 5);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "activity")
	if err != nil || result.From != before || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for where, want := range map[string]int{
		"error_projects WHERE id='busy' AND last_event_ms=7200500":                                 1,
		"error_projects WHERE id='quiet' AND last_event_ms IS NULL":                                1,
		"error_project_counts_1h":                                                                  2,
		"error_project_counts_1h WHERE project_id='busy' AND (ts,n) IN (VALUES (3600,7),(7200,1))": 2,
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != want {
			t.Errorf("%s: count=%d, want %d, %v", where, n, want, err)
		}
	}
	for _, bad := range []string{
		"INSERT INTO error_project_counts_1h VALUES ('busy', 3601, 1)",
		"INSERT INTO error_project_counts_1h VALUES ('busy', 10800, 0)",
		"INSERT INTO error_project_counts_1h VALUES ('missing', 3600, 1)",
	} {
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, bad) }); err == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}
