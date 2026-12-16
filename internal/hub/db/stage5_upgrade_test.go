package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS5_DB_1_Stage4Upgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stage0_upgrade.sql", "stage1a_upgrade.sql", "stage1b_upgrade.sql", "stage2_upgrade.sql", "stage3_upgrade.sql", "stage4_upgrade.sql"} {
		fixture, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, string(fixture)) }); err != nil {
			t.Fatal(err)
		}
	}
	result, err := d.Migrate(ctx, dir, "stage5")
	if err != nil || result.From != 9 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"users WHERE id='user'", "sessions WHERE id='session'", "counters WHERE name='seed' AND value=42",
		"settings WHERE public_url='https://seed.example.test'",
		"workspaces WHERE id='workspace' AND limit_error_projects=5 AND limit_backup_gb=20", "workspace_members WHERE user_id='user'",
		"invites WHERE id='invite'", "audit_log WHERE action='fixture.seed'", "notification_channels WHERE id='seed'",
		"alert_rules WHERE id='seed'", "alert_rule_channels WHERE rule_id='seed'", "incidents WHERE id='seed'",
		"notifications_log WHERE id='seed'", "maintenance_state WHERE task='seed'",
		`servers WHERE id='fixture-server' AND workspace_id='workspace' AND token_hash=zeroblob(32)
			AND token_prefix='wta_fixture_' AND token_gen=1 AND enrolled_ms=2
			AND status='pending' AND status_since_ms IS NULL AND last_sample_ms=3600000 AND grace_until_ms IS NULL
			AND docker_enabled=0 AND docker_alert_removed=0
			AND sample_interval_s=10 AND send_interval_s=30 AND disk_interval_s=60
			AND mounts_exclude='["/boot","/boot/*","/snap/*"]' AND nic_exclude='["lo","veth*","docker*","br-*"]'`,
		"agent_commands WHERE id='01ARZ3NDEKTSV4RRFFQ69G5FAV' AND server_id='fixture-server'",
		"sites WHERE id='site' AND workspace_id='workspace'", "site_state WHERE site_id='site' AND status='up'",
		"site_status_log WHERE site_id='site' AND ts_ms=1", "site_checks WHERE site_id='site' AND ts_ms=1 AND ok=1",
		"site_checks_1h WHERE site_id='site' AND checks=1", "ssl_targets WHERE id='ssl' AND host='seed.example.test'",
		"ssl_target_sites WHERE ssl_target_id='ssl' AND site_id='site'",
		"metrics_state WHERE id=1 AND minute_done=3600 AND raw_pruned_before=0",
		"metrics_raw WHERE server_id='fixture-server' AND ts=3600",
		"metrics_1m WHERE server_id='fixture-server' AND ts=3600",
		"metrics_1h WHERE server_id='fixture-server' AND ts=3600",
		"disk_metrics_1m WHERE server_id='fixture-server' AND ts=3600",
		"disk_metrics_1h WHERE server_id='fixture-server' AND ts=3600",
		"rollup_dirty WHERE server_id='fixture-server' AND minute=3600",
		"server_containers WHERE server_id='fixture-server' AND updated_ms=3600000",
		"error_projects WHERE id='p' AND workspace_id='workspace'",
		"error_issues WHERE id='i' AND project_id='p'",
		"error_events WHERE issue_id='i' AND received_ms=1",
		"error_event_ids WHERE project_id='p' AND received_ms=1",
		"error_counts_1h WHERE issue_id='i' AND n=1",
		"error_user_hashes WHERE issue_id='i' AND h=zeroblob(16)",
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
	assertGoldenSchema(ctx, t, d.Reader())
}

func TestS5_DB_3_BackupConstraints(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('ws','Workspace','ws',1,1);
INSERT INTO servers(id,workspace_id,name,created,updated) VALUES ('s','ws','Server',1,1);
INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,updated)
VALUES ('repo','ws','s','Server','restic/s',1,1);
INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('src','s','db','sqlite',1,1);
INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('job','src',1,1,1);
INSERT INTO backup_runs(id,job_id,trigger,command_id,request_id,created_ms)
VALUES ('run','job','manual','cmd','request',1);
INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,file_name,time_ms,received_ms,size_bytes)
VALUES ('repo',printf('%064d',0),'00000000','db','db.sql',1,1,0);
INSERT INTO backup_read_tokens(id,repo_id,token_hash,created_ms,expires_ms) VALUES ('token','repo',zeroblob(32),1,2);`)
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		table   string
		updates []string
	}{
		{"workspaces", []string{"limit_backup_gb=-1", "limit_backup_gb=1001"}},
		{"backup_repos", []string{
			"workspace_id='missing'", "server_name=''", "server_name=printf('%081d',0)", "location='restic/other'",
			"restic_version=printf('%0201d',0)", "used_bytes=-1", "trash_bytes=-1", "unknown_snapshots=-1",
			"last_maintenance_ok=2", "last_check_ok=2", "maint_request_id=''", "maint_request_id=printf('%065d',0)",
			"window_start_bytes=-1", "window_deleted_bytes=-1", "window_allowed=2", "window_held=2",
			"large_cleanup_allowed=2", "archived_ms=2", "archived_ms=2,archived_reason='other'",
			"window_command_id='cmd'", "window_close_ms=2", "workspace_purged_ms=2",
		}},
		{"backup_sources", []string{
			"server_id='missing'", "name=''", "name=printf('%041d',0)", "name='Bad'", "type='other'",
			"docker=printf('%0129d',0)", "database=printf('%0256d',0)", "present=2", "absent_ms=2",
			"error=printf('%0501d',0)", "tool_version=printf('%0201d',0)",
		}},
		{"backup_jobs", []string{
			"source_id='missing'", "enabled=2,enabled_ms=1", "enabled=1", "schedule=''", "schedule=printf('%0101d',0)",
			"retention='invalid'", "retention='[]'", "retention_pending='[]',retention_effective_ms=2",
			"retention_pending='{}'", "timeout_s=59", "timeout_s=21601", "last_status='other'", "last_size_bytes=-1",
		}},
		{"backup_runs", []string{
			"job_id='missing'", "trigger='other'", "request_id=''", "request_id=printf('%065d',0)", "status='other'",
			"duration_ms=-1", "status='success',snapshot_id=printf('%063d',0)",
			"status='success',snapshot_id=printf('%064s','G')", "dump_bytes=-1", "added_bytes=-1",
			"error=printf('%0501d',0)", "log_tail=printf('%04097d',0)", "trigger='schedule'", "status='success'",
		}},
		{"backup_snapshots", []string{
			"repo_id='missing'", "snapshot_id=printf('%063d',0)", "snapshot_id=printf('%064s','G')",
			"short_id='0000000'", "short_id='0000000G'", "source_name=''", "source_name=printf('%041d',0)",
			"job_id='missing'", "file_name='a'", "file_name=printf('%048d',0)", "size_bytes=-1", "present=2", "absent_ms=2",
		}},
		{"backup_read_tokens", []string{"repo_id='missing'", "user_id='missing'", "token_hash=zeroblob(31)", "expires_ms=1", "as_of_ms=2"}},
	} {
		for _, update := range tc.updates {
			t.Run(tc.table+"/"+update, func(t *testing.T) {
				rejectBackupSQL(t, d, "UPDATE "+tc.table+" SET "+update)
			})
		}
	}
	for _, tc := range []struct{ name, statement string }{
		{"repo primary key", "INSERT INTO backup_repos SELECT * FROM backup_repos"},
		{"one repo per server", "INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,updated) VALUES ('new','ws','s','Server','restic/s',1,1)"},
		{"source primary key", "INSERT INTO backup_sources SELECT * FROM backup_sources"},
		{"source name unique per server", "INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('new','s','db','sqlite',1,1)"},
		{"job primary key", "INSERT INTO backup_jobs SELECT * FROM backup_jobs"},
		{"one job per source", "INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('new','src',1,1,1)"},
		{"run primary key", "INSERT INTO backup_runs SELECT * FROM backup_runs"},
		{"command unique", "INSERT INTO backup_runs(id,job_id,trigger,command_id,created_ms) VALUES ('new','job','manual','cmd',1)"},
		{"request unique per job", "INSERT INTO backup_runs(id,job_id,trigger,command_id,request_id,created_ms) VALUES ('new','job','manual','new','request',1)"},
		{"slot unique per job", "INSERT INTO backup_runs(id,job_id,trigger,slot_ms,command_id,created_ms) VALUES ('one','job','schedule',2,'one',1),('two','job','schedule',2,'two',1)"},
		{"snapshot primary key", "INSERT INTO backup_snapshots SELECT * FROM backup_snapshots"},
		{"token primary key", "INSERT INTO backup_read_tokens SELECT * FROM backup_read_tokens"},
		{"token hash unique", "INSERT INTO backup_read_tokens(id,repo_id,token_hash,created_ms,expires_ms) VALUES ('new','repo',zeroblob(32),1,2)"},
	} {
		t.Run(tc.name, func(t *testing.T) { rejectBackupSQL(t, d, tc.statement) })
	}
}

func rejectBackupSQL(t *testing.T, d *DB, statement string) {
	t.Helper()
	err := d.Write(t.Context(), func(tx *Tx) error { return execSQL(t.Context(), tx, statement) })
	if err == nil || !strings.Contains(err.Error(), "constraint failed") {
		t.Fatalf("expected constraint failure, got %v", err)
	}
}
