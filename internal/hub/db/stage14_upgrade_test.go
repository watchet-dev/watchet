package db

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestS14_MIG_1_BackupTargetsUpgrade upgrades Stage 5 repositories with their snapshots and read tokens: each stays a
// disk repository of the hub target with all its values, its children stay attached and still cascade, and jobs get
// the shrink alert.
func TestS14_MIG_1_BackupTargetsUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 19); err != nil {
		t.Fatal(err)
	}
	const name = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1);
INSERT INTO servers(id,workspace_id,name,created,updated) VALUES ('s','ws','Server',1,1);
INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,initialized_ms,used_bytes,trash_bytes,updated)
VALUES ('repo','ws','s','Server','restic/s',1,2,30,4,5),
       ('old','ws','gone','Gone','restic/gone',1,NULL,0,0,1);
UPDATE backup_repos SET archived_ms=9,archived_reason='server_deleted' WHERE id='old';
INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('source','s','db','sqlite',1,1);
INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('job','source',1,1,1);
INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,job_id,file_name,time_ms,received_ms,size_bytes,present)
VALUES ('repo','`+name+`','aaaaaaaa','db','job','db.sqlite',1,1,10,1);
INSERT INTO backup_read_tokens(id,repo_id,token_hash,created_ms,expires_ms) VALUES ('token','repo',zeroblob(32),1,2);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage14")
	if err != nil || result.From != 19 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		`backup_repos WHERE id='repo' AND storage='disk' AND target_id IS NULL AND location='restic/s' AND initialized_ms=2
			AND used_bytes=30 AND trash_bytes=4 AND move_state IS NULL AND moved_ms IS NULL AND archived_ms IS NULL AND updated=5`,
		"backup_repos WHERE id='old' AND storage='disk' AND archived_ms=9 AND archived_reason='server_deleted'",
		"backup_jobs WHERE id='job' AND shrink_alert=1",
		"backup_snapshots WHERE repo_id='repo' AND job_id='job' AND present=1",
		"backup_read_tokens WHERE id='token' AND repo_id='repo'",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
	var violations int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&violations); err != nil || violations != 0 {
		t.Fatalf("foreign key check = %d, %v", violations, err)
	}
	for _, tc := range []struct {
		name, statement string
		ok              bool
	}{
		{"a second active repository of a server", "INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,updated) VALUES ('two','ws','s','Server','restic/s',1,1)", false},
		{"a disk repository elsewhere", "UPDATE backup_repos SET location='s' WHERE id='repo'", false},
		{"a bucket repository at its server id", "UPDATE backup_repos SET storage='bucket',location='s' WHERE id='repo'", true},
		{"a frozen repository", "UPDATE backup_repos SET archived_ms=10,archived_reason='target_changed' WHERE id='repo'", true},
		{"a moving bucket repository", "UPDATE backup_repos SET move_state='copying' WHERE id='repo'", false},
	} {
		err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, tc.statement) })
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, "DELETE FROM backup_repos WHERE id='repo'") }); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"backup_snapshots", "backup_read_tokens"} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE repo_id='repo'").Scan(&n); err != nil || n != 0 {
			t.Errorf("%s kept %d rows of a deleted repository, %v", table, n, err)
		}
	}
	assertGoldenSchema(ctx, t, d.Reader())
}

// TestS14_MIG_2_StorageAccessUpgrade upgrades buckets stored before names: each takes its bucket's name, cut to
// the 60 characters a name holds. Workspaces that exist keep hub storage; one made after the upgrade has it off.
func TestS14_MIG_2_StorageAccessUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 21); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("b", 63)
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1);
INSERT INTO backup_targets(id,workspace_id,kind,state,proposed_by,proposed_ms,approved_ms,effective_ms,updated)
VALUES ('hub','ws','hub','retired','u',1,1,1,1);
INSERT INTO backup_targets(id,workspace_id,kind,endpoint,bucket,access_key_id,secret_key,state,proposed_by,proposed_ms,
	approved_ms,effective_ms,updated)
VALUES ('own','ws','bucket','https://s3.example.com','backups','AK','sealed','active','u',1,1,1,1),
       ('next','ws','bucket','https://s3.example.com','`+long+`','AK','sealed','proposed','u',2,NULL,NULL,2);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage14-access")
	if err != nil || result.From != 21 || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('new', 'New', 'new', 2, 2)")
	}); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{
		"backup_targets WHERE id='hub' AND name=''",
		"backup_targets WHERE id='own' AND name='backups'",
		"backup_targets WHERE id='next' AND name='" + long[:60] + "' AND bucket='" + long + "'",
		"workspaces WHERE id='ws' AND allow_hub_storage=1",
		"workspaces WHERE id='new' AND allow_hub_storage=0",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
}

// TestS14_MIG_3_TargetErrorsUpgrade upgrades a change that waits to apply and its repository: neither has an error, a
// time without access or a setup to repeat.
func TestS14_MIG_3_TargetErrorsUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1);
INSERT INTO servers(id,workspace_id,name,created,updated) VALUES ('s','ws','Server',1,1);
INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,initialized_ms,updated)
VALUES ('repo','ws','s','Server','restic/s',1,2,5);
INSERT INTO backup_targets(id,workspace_id,kind,name,endpoint,bucket,access_key_id,secret_key,state,proposed_by,
	proposed_ms,approved_ms,effective_ms,updated)
VALUES ('next','ws','bucket','Next','https://s3.example.com','next','AK','sealed','approved','u',1,2,3,4);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage14-errors")
	if err != nil || result.From != 22 || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"backup_targets WHERE id='next' AND state='approved' AND effective_ms=3 AND apply_error='' AND apply_error_ms IS NULL AND updated=4",
		"backup_repos WHERE id='repo' AND initialized_ms=2 AND unreadable_since_ms IS NULL AND setup_again=0 AND updated=5",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: count=%d, %v", where, n, err)
		}
	}
}

// TestS14_MIG_4_WindowHistoryUpgrade upgrades repositories with a maintenance window behind them: the brake compares
// the next window with it, unless a large cleanup was allowed in it. No purge has begun.
func TestS14_MIG_4_WindowHistoryUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	const before = 24 // the last migration these tables had before 0026_backup_window_history.sql
	if err := d.migrateTo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1);
INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,window_command_id,window_open_ms,window_close_ms,
	window_start_bytes,window_allowed,updated)
VALUES ('normal','ws','a','A','restic/a',1,'one',10,20,300,0,5),
       ('allowed','ws','b','B','restic/b',1,'two',10,20,300,1,5),
       ('fresh','ws','c','C','restic/c',1,NULL,NULL,NULL,0,0,5);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage14-windows")
	if err != nil || result.From != before || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for where, want := range map[string]int{
		"backup_windows": 1,
		"backup_windows WHERE repo_id='normal' AND command_id='one' AND open_ms=10 AND start_bytes=300": 1,
		"backup_repos WHERE purge_started_ms IS NULL AND updated=5":                                     3,
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != want {
			t.Errorf("%s: count=%d, want %d, %v", where, n, want, err)
		}
	}
}
