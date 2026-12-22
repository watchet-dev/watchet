package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS4_DB_1_Stage3Upgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stage0_upgrade.sql", "stage1a_upgrade.sql", "stage1b_upgrade.sql", "stage2_upgrade.sql", "stage3_upgrade.sql"} {
		fixture, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, string(fixture)) }); err != nil {
			t.Fatal(err)
		}
	}
	result, err := d.Migrate(ctx, dir, "stage4")
	if err != nil || result.From != 8 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"users WHERE id='user'", "sessions WHERE id='session'", "counters WHERE name='seed' AND value=42",
		"settings WHERE public_url='https://seed.example.test'",
		"workspaces WHERE id='workspace' AND limit_error_projects=5", "workspace_members WHERE user_id='user'",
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

func TestS4_DB_3_ErrorConstraints(t *testing.T) {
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
INSERT INTO error_projects(id,workspace_id,int_id,name,public_key,user_hash_key,created,updated)
    VALUES ('p','ws',1,'Project',printf('%032d', 0),'fixture',1,1),
           ('q','ws',2,'Second',printf('%032d', 1),'fixture',1,1);
INSERT INTO error_issues(id,project_id,fingerprint,title,level,platform,first_seen_ms,last_seen_ms,last_received_ms,created,updated)
    VALUES ('i','p',printf('%064d', 0),'Issue','error','php',1,1,1,1,1);
INSERT INTO error_events(project_id,id,issue_id,ts_ms,received_ms,level,size,data)
    VALUES ('p',printf('%032d', 0),'i',1,1,'error',1,zeroblob(1));
INSERT INTO error_event_ids VALUES ('p',printf('%032d', 0),1);
INSERT INTO error_counts_1h VALUES ('i',0,1);
INSERT INTO error_user_hashes VALUES ('i',zeroblob(16));`)
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, stmt string }{
		{"limit_error_projects/1", `UPDATE workspaces SET limit_error_projects=-1`},
		{"limit_error_projects/2", `UPDATE workspaces SET limit_error_projects=1001`},
		{"int_id/1", `UPDATE error_projects SET int_id=0 WHERE id='p'`},
		{"int_id/2", `UPDATE error_projects SET int_id=2147483648 WHERE id='p'`},
		{"int_id/3", `UPDATE error_projects SET int_id=2 WHERE id='p'`},
		{"name/1", `UPDATE error_projects SET name='' WHERE id='p'`},
		{"name/2", `UPDATE error_projects SET name=printf('%081d', 0) WHERE id='p'`},
		{"platform/1", `UPDATE error_projects SET platform='invalid' WHERE id='p'`},
		{"public_key/1", `UPDATE error_projects SET public_key='AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA' WHERE id='p'`},
		{"public_key/2", `UPDATE error_projects SET public_key='a' WHERE id='p'`},
		{"public_key/3", `UPDATE error_projects SET public_key=printf('%032d', 1) WHERE id='p'`},
		{"allowed_origins/1", `UPDATE error_projects SET allowed_origins='invalid' WHERE id='p'`},
		{"allowed_origins/2", `UPDATE error_projects SET allowed_origins='{}' WHERE id='p'`},
		{"allowed_origins/3", `UPDATE error_projects SET allowed_origins=json_array('','','','','','','','','','','','','','','','','','','','','') WHERE id='p'`},
		{"allowed_origins/4", `UPDATE error_projects SET allowed_origins=json_array(printf('%06000d', 0)) WHERE id='p'`},
		{"rate_limit_per_min/1", `UPDATE error_projects SET rate_limit_per_min=0 WHERE id='p'`},
		{"rate_limit_per_min/2", `UPDATE error_projects SET rate_limit_per_min=601 WHERE id='p'`},
		{"retention_d/1", `UPDATE error_projects SET retention_d=0 WHERE id='p'`},
		{"retention_d/2", `UPDATE error_projects SET retention_d=91 WHERE id='p'`},
		{"storage_budget_mb/1", `UPDATE error_projects SET storage_budget_mb=9 WHERE id='p'`},
		{"storage_budget_mb/2", `UPDATE error_projects SET storage_budget_mb=1025 WHERE id='p'`},
		{"max_issues/1", `UPDATE error_projects SET max_issues=9 WHERE id='p'`},
		{"max_issues/2", `UPDATE error_projects SET max_issues=10001 WHERE id='p'`},
		{"paused/1", `UPDATE error_projects SET paused=2 WHERE id='p'`},
		{"scrub_enabled/1", `UPDATE error_projects SET scrub_enabled=2 WHERE id='p'`},
		{"ip_mode/1", `UPDATE error_projects SET ip_mode='invalid' WHERE id='p'`},
		{"keep_email/1", `UPDATE error_projects SET keep_email=2 WHERE id='p'`},
		{"keep_extra/1", `UPDATE error_projects SET keep_extra=2 WHERE id='p'`},
		{"alert_include_message/1", `UPDATE error_projects SET alert_include_message=2 WHERE id='p'`},
		{"min_alert_level/1", `UPDATE error_projects SET min_alert_level='invalid' WHERE id='p'`},
		{"alert_envs/1", `UPDATE error_projects SET alert_envs='invalid' WHERE id='p'`},
		{"alert_envs/2", `UPDATE error_projects SET alert_envs='{}' WHERE id='p'`},
		{"alert_envs/3", `UPDATE error_projects SET alert_envs=json_array('','','','','','','','','','','') WHERE id='p'`},
		{"alert_envs/4", `UPDATE error_projects SET alert_envs=json_array(printf('%01000d', 0)) WHERE id='p'`},
		{"stored_bytes/1", `UPDATE error_projects SET stored_bytes=-1 WHERE id='p'`},
		{"dropped_rate/1", `UPDATE error_projects SET dropped_rate=-1 WHERE id='p'`},
		{"dropped_size/1", `UPDATE error_projects SET dropped_size=-1 WHERE id='p'`},
		{"dropped_invalid/1", `UPDATE error_projects SET dropped_invalid=-1 WHERE id='p'`},
		{"dropped_flood/1", `UPDATE error_projects SET dropped_flood=-1 WHERE id='p'`},
		{"dropped_budget/1", `UPDATE error_projects SET dropped_budget=-1 WHERE id='p'`},
		{"digest_count/1", `UPDATE error_projects SET digest_count=-1 WHERE id='p'`},
		{"workspace_id/1", `UPDATE error_projects SET workspace_id='missing' WHERE id='p'`},
		{"fingerprint/1", `UPDATE error_issues SET fingerprint=printf('%063d', 1)`},
		{"fingerprint/2", `UPDATE error_issues SET fingerprint=printf('%064s', 'G')`},
		{"grouping_version/1", `UPDATE error_issues SET grouping_version=0`},
		{"title/1", `UPDATE error_issues SET title=''`},
		{"title/2", `UPDATE error_issues SET title='ééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééx'`},
		{"culprit/1", `UPDATE error_issues SET culprit=printf('%0201d', 0)`},
		{"level/1", `UPDATE error_issues SET level='invalid'`},
		{"platform/1", `UPDATE error_issues SET platform='laravel'`},
		{"status/1", `UPDATE error_issues SET status='invalid'`},
		{"status/2", `UPDATE error_issues SET status='resolved'`},
		{"first_seen_ms/1", `UPDATE error_issues SET first_seen_ms=2`},
		{"event_count/1", `UPDATE error_issues SET event_count=-1`},
		{"user_count/1", `UPDATE error_issues SET user_count=-1`},
		{"user_count/2", `UPDATE error_issues SET user_count=1001`},
		{"environments/1", `UPDATE error_issues SET environments='invalid'`},
		{"environments/2", `UPDATE error_issues SET environments='{}'`},
		{"environments/3", `UPDATE error_issues SET environments=json_array('','','','','','','','','','','')`},
		{"first_release/1", `UPDATE error_issues SET first_release=printf('%0201d', 0)`},
		{"last_release/1", `UPDATE error_issues SET last_release=printf('%0201d', 0)`},
		{"last_env/1", `UPDATE error_issues SET last_env=printf('%0201d', 0)`},
		{"resolved_in_release/1", `UPDATE error_issues SET resolved_in_release='release'`},
		{"resolved_in_release/2", `UPDATE error_issues SET resolved_in_release='',status='resolved',resolved_ms=1`},
		{"resolved_in_release/3", `UPDATE error_issues SET resolved_in_release=printf('%0201d', 0),status='resolved',resolved_ms=1`},
		{"ignored_until_ms/1", `UPDATE error_issues SET ignored_until_ms=1`},
		{"ignore_until_count/1", `UPDATE error_issues SET ignore_until_count=0`},
		{"regression_count/1", `UPDATE error_issues SET regression_count=-1`},
		{"pending_alert/1", `UPDATE error_issues SET pending_alert='invalid'`},
		{"project_id/1", `UPDATE error_issues SET project_id='missing'`},
		{"id/1", `UPDATE error_events SET id='a'`},
		{"id/2", `UPDATE error_events SET id='AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'`},
		{"issue_id/1", `UPDATE error_events SET issue_id='missing'`},
		{"level/1", `UPDATE error_events SET level='invalid'`},
		{"release/1", `UPDATE error_events SET release=printf('%0201d', 0)`},
		{"environment/1", `UPDATE error_events SET environment=printf('%0201d', 0)`},
		{"message/1", `UPDATE error_events SET message=printf('%0201d', 0)`},
		{"size/1", `UPDATE error_events SET size=0,data=zeroblob(0)`},
		{"size/2", `UPDATE error_events SET size=66561,data=zeroblob(66561)`},
		{"data/1", `UPDATE error_events SET data=zeroblob(2)`},
		{"ts/1", `UPDATE error_counts_1h SET ts=1`},
		{"n/1", `UPDATE error_counts_1h SET n=0`},
		{"issue_id/1", `UPDATE error_counts_1h SET issue_id='missing'`},
		{"h/1", `UPDATE error_user_hashes SET h=zeroblob(15)`},
		{"issue_id/1", `UPDATE error_user_hashes SET issue_id='missing'`},
		{"issue fingerprint unique", "INSERT INTO error_issues (id,project_id,fingerprint,title,level,platform,first_seen_ms,last_seen_ms,last_received_ms,created,updated) SELECT 'duplicate',project_id,fingerprint,title,level,platform,first_seen_ms,last_seen_ms,last_received_ms,created,updated FROM error_issues"},
		{"event primary key", "INSERT INTO error_events SELECT * FROM error_events"},
		{"ledger primary key", "INSERT INTO error_event_ids SELECT * FROM error_event_ids"},
		{"count primary key", "INSERT INTO error_counts_1h SELECT * FROM error_counts_1h"},
		{"user hash primary key", "INSERT INTO error_user_hashes SELECT * FROM error_user_hashes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, tc.stmt) })
			if err == nil || !strings.Contains(err.Error(), "constraint failed") {
				t.Fatalf("expected constraint failure, got %v", err)
			}
		})
	}
}
