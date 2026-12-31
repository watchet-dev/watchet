package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS3_DB_0_S3_DB_1_Stage2Upgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migratedDB(t, filepath.Join(dir, "watchet.db"), 7)
	ctx := t.Context()
	for _, name := range []string{"stage0_upgrade.sql", "stage1a_upgrade.sql", "stage1b_upgrade.sql", "stage2_upgrade.sql"} {
		fixture, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, string(fixture)) }); err != nil {
			t.Fatal(err)
		}
	}
	result, err := d.Migrate(ctx, dir, "stage3")
	if err != nil || result.From != 7 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"users WHERE id='user'", "sessions WHERE id='session'", "counters WHERE name='seed' AND value=42",
		"settings WHERE public_url='https://seed.example.test'",
		"workspaces WHERE id='workspace'", "workspace_members WHERE user_id='user'",
		"invites WHERE id='invite'", "audit_log WHERE action='fixture.seed'", "notification_channels WHERE id='seed'",
		"alert_rules WHERE id='seed'", "alert_rule_channels WHERE rule_id='seed'", "incidents WHERE id='seed'",
		"notifications_log WHERE id='seed'", "maintenance_state WHERE task='seed'",
		`servers WHERE id='fixture-server' AND workspace_id='workspace' AND token_hash=zeroblob(32)
			AND token_prefix='wta_fixture_' AND token_gen=1 AND enrolled_ms=2
			AND status='pending' AND status_since_ms IS NULL AND last_sample_ms IS NULL AND grace_until_ms IS NULL
			AND docker_enabled=0 AND docker_alert_removed=0
			AND sample_interval_s=10 AND send_interval_s=30 AND disk_interval_s=60
			AND mounts_exclude='["/boot","/boot/*","/snap/*"]' AND nic_exclude='["lo","veth*","docker*","br-*"]'`,
		"agent_commands WHERE id='01ARZ3NDEKTSV4RRFFQ69G5FAV' AND server_id='fixture-server'",
		"sites WHERE id='site' AND workspace_id='workspace'", "site_state WHERE site_id='site' AND status='up'",
		"site_status_log WHERE site_id='site' AND ts_ms=1", "site_checks WHERE site_id='site' AND ts_ms=1 AND ok=1",
		"site_checks_1h WHERE site_id='site' AND checks=1", "ssl_targets WHERE id='ssl' AND host='seed.example.test'",
		"ssl_target_sites WHERE ssl_target_id='ssl' AND site_id='site'",
		"metrics_state WHERE id=1 AND minute_done=0 AND raw_pruned_before=0",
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

func TestS3_DB_3_S3_DB_7_MetricsConstraints(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migratedDB(t, filepath.Join(dir, "watchet.db"), latestMigration(t))
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('ws','Workspace','ws',1,1);
INSERT INTO servers(id,workspace_id,name,created,updated) VALUES ('s','ws','Server',1,1);`)
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, stmt string
		arg        string
	}{
		{name: "minute alignment", stmt: "INSERT INTO metrics_1m (server_id,ts,n) VALUES ('s',1,1)"},
		{name: "hour alignment", stmt: "INSERT INTO metrics_1h (server_id,ts,n) VALUES ('s',60,1)"},
		{name: "sample count", stmt: "INSERT INTO metrics_1m (server_id,ts,n) VALUES ('s',0,0)"},
		{name: "disk percentage", stmt: "INSERT INTO disk_metrics_1m VALUES ('s','/',0,1,0,1,101,NULL,1)"},
		{name: "mount length", stmt: "INSERT INTO disk_metrics_1m VALUES ('s',?,0,1,0,1,100,NULL,1)", arg: "/" + strings.Repeat("a", 128)},
		{name: "mount byte length", stmt: "INSERT INTO disk_metrics_1m VALUES ('s',?,0,1,0,1,100,NULL,1)", arg: "/" + strings.Repeat("é", 64)},
		{name: "temperature minute alignment", stmt: "INSERT INTO temp_metrics_1m VALUES ('s','CPU',1,'cpu',1,1,1)"},
		{name: "temperature hour alignment", stmt: "INSERT INTO temp_metrics_1h VALUES ('s','CPU',60,'cpu',1,1,1)"},
		{name: "sensor byte length", stmt: "INSERT INTO temp_metrics_1m VALUES ('s',?,0,'cpu',1,1,1)", arg: "a" + strings.Repeat("é", 32)},
		{name: "sensor kind", stmt: "INSERT INTO temp_metrics_1m VALUES ('s','CPU',0,'fan',1,1,1)"},
		{name: "temperature range", stmt: "INSERT INTO temp_metrics_1m VALUES ('s','CPU',0,'cpu',1,200001,1)"},
		{name: "temperature sample count", stmt: "INSERT INTO temp_metrics_1h VALUES ('s','CPU',0,'cpu',1,1,0)"},
		{name: "container byte length", stmt: "INSERT INTO server_containers (server_id,name,state,updated_ms) VALUES ('s',?,'running',1)", arg: "a" + strings.Repeat("é", 64)},
		{name: "container state", stmt: "INSERT INTO server_containers (server_id,name,state,updated_ms) VALUES ('s','name','invalid',1)"},
		{name: "missing unseen container", stmt: "INSERT INTO server_containers (server_id,name,state,updated_ms) VALUES ('s','name','missing',1)"},
		{name: "container history minute alignment", stmt: "INSERT INTO container_metrics_1m VALUES ('s','web',1,1,1,1,1,1,1)"},
		{name: "container history hour alignment", stmt: "INSERT INTO container_metrics_1h VALUES ('s','web',60,1,1,1,1,1,1)"},
		{name: "container history without a value", stmt: "INSERT INTO container_metrics_1h VALUES ('s','web',0,0,0,0,0,0,0)"},
		{name: "container history processor", stmt: "INSERT INTO container_metrics_1m VALUES ('s','web',0,1,101,1,1,1,1)"},
		{name: "container history retention", stmt: "UPDATE settings SET retention_containers_1h_d=0"},
		{name: "fan minute alignment", stmt: "INSERT INTO fan_metrics_1m VALUES ('s','pwmfan',1,1,1,1)"},
		{name: "fan hour alignment", stmt: "INSERT INTO fan_metrics_1h VALUES ('s','pwmfan',60,1,1,1)"},
		{name: "fan speed", stmt: "INSERT INTO fan_metrics_1m VALUES ('s','pwmfan',0,1,100001,1)"},
		{name: "singleton state", stmt: "INSERT INTO metrics_state VALUES (2,0,0)"},
		{name: "sample interval min", stmt: "UPDATE servers SET sample_interval_s=4"},
		{name: "sample interval max", stmt: "UPDATE servers SET sample_interval_s=61"},
		{name: "send interval min", stmt: "UPDATE servers SET send_interval_s=9"},
		{name: "send interval max", stmt: "UPDATE servers SET send_interval_s=301"},
		{name: "disk interval min", stmt: "UPDATE servers SET disk_interval_s=9"},
		{name: "disk interval max", stmt: "UPDATE servers SET disk_interval_s=3601"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := d.Write(ctx, func(tx *Tx) error {
				if tc.arg != "" {
					_, err := tx.ExecContext(ctx, tc.stmt, tc.arg)
					return err
				}
				return execSQL(ctx, tx, tc.stmt)
			})
			if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
				t.Fatalf("expected CHECK constraint error, got %v", err)
			}
		})
	}
}
