package db

import (
	"path/filepath"
	"testing"
)

// TestS24_REL_3_ReleasesFromIssuesAndEvents upgrades issues from before migration 0048: their releases come from the
// stored events and from the first and last release of each issue.
func TestS24_REL_3_ReleasesFromIssuesAndEvents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const before = 46
	d := migratedDB(t, filepath.Join(dir, "watchet.db"), before)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('team', 'Team', 'team', 1, 1);
INSERT INTO error_projects (id, workspace_id, int_id, name, public_key, user_hash_key, created, updated) VALUES
	('shop', 'team', 1, 'Shop', printf('%032d', 1), 'x', 1, 1), ('blog', 'team', 2, 'Blog', printf('%032d', 2), 'x', 1, 1);
INSERT INTO error_issues (id, project_id, fingerprint, title, level, platform, first_seen_ms, last_seen_ms, last_received_ms,
	first_release, last_release, created, updated) VALUES
	('a', 'shop', printf('%064d', 1), 'A', 'error', 'other', 1, 900, 900, 'r1', 'r3', 100, 1),
	('b', 'shop', printf('%064d', 2), 'B', 'error', 'other', 1, 60, 60, 'r1', 'r1', 50, 1),
	('late', 'blog', printf('%064d', 3), 'Late', 'error', 'other', 700, 700, 500, 'r1', '', 500, 1),
	('none', 'blog', printf('%064d', 4), 'None', 'error', 'other', 1, 1, 1, '', '', 1, 1);
INSERT INTO error_events (project_id, id, issue_id, ts_ms, received_ms, level, release, size, data) VALUES
	('shop', printf('%032d', 1), 'a', 1, 300, 'error', 'r2', 1, x'00'),
	('shop', printf('%032d', 2), 'a', 1, 400, 'error', 'r2', 1, x'00'),
	('shop', printf('%032d', 3), 'a', 1, 900, 'error', 'r3', 1, x'00'),
	('blog', printf('%032d', 4), 'none', 1, 1, 'error', '', 1, x'00');
-- A release per error: more than a project keeps.
INSERT INTO error_projects (id, workspace_id, int_id, name, public_key, user_hash_key, created, updated)
	VALUES ('builds', 'team', 3, 'Builds', printf('%032d', 3), 'x', 1, 1);
WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<1002)
INSERT INTO error_issues (id, project_id, fingerprint, title, level, platform, first_seen_ms, last_seen_ms, last_received_ms,
	first_release, last_release, created, updated)
	SELECT 'build'||n, 'builds', printf('%064d', 100+n), 'B', 'error', 'other', n, n, n, 'b'||n, 'b'||n, n, n FROM seed;`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "releases")
	if err != nil || result.From != before || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for where, want := range map[string]int{
		"error_issue_releases WHERE issue_id NOT LIKE 'build%'": 5,
		`error_issue_releases WHERE (issue_id,release,last_seen_ms) IN
			(VALUES ('a','r1',100),('a','r2',400),('a','r3',900),('b','r1',60),('late','r1',500))`: 5,
		"error_releases WHERE project_id<>'builds'":                   4,
		"error_releases WHERE project_id='builds' AND last_seen_ms>2": 1000,
		"error_releases WHERE project_id='builds'":                    1000,
		`error_releases WHERE (project_id,release,first_seen_ms,last_seen_ms) IN
			(VALUES ('shop','r1',50,100),('shop','r2',300,400),('shop','r3',900,900),('blog','r1',500,500))`: 4,
		"error_issues WHERE last_spike_alert_ms IS NOT NULL": 0,
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != want {
			t.Errorf("%s: count=%d, want %d, %v", where, n, want, err)
		}
	}
}
