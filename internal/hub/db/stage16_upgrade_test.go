package db

import (
	"path/filepath"
	"testing"
)

// TestS16_CH_1_ChannelTypesUpgrade upgrades a Stage 15 channel with a rule, an incident and a delivery: the channel
// keeps every value and reference, the new types are allowed and an unknown one is not, the new columns start
// empty, and a deleted channel still cascades to its rules and leaves its deliveries.
func TestS16_CH_1_ChannelTypesUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1);
INSERT INTO notification_channels (id, workspace_id, name, type, enabled, is_default, config, last_status, last_error,
                                   last_sent_ms, created, updated, lang, tz)
VALUES ('ch', 'ws', 'Ops', 'webhook', 0, 1, 'v1:sealed', 'failed', 'webhook: HTTP 500', 7, 2, 3, 'ru', 'Europe/Berlin');
INSERT INTO alert_rules (id, workspace_id, name, kind, target_type, created, updated)
VALUES ('rule', 'ws', 'Down', 'site_down', 'site', 1, 1);
INSERT INTO alert_rule_channels VALUES ('rule', 'ch');
INSERT INTO incidents (id, workspace_id, source_type, source_id, source_name, kind, severity, state, dedupe_key, url,
                       started_ms, last_seen_ms, acked, created, updated)
VALUES ('inc', 'ws', 'site', 'api', 'API', 'site_down', 'critical', 'open', 'ws:site:api:site_down', '/w/team/sites/api',
        10, 11, 1, 10, 11);
INSERT INTO notifications_log (id, workspace_id, incident_id, channel_id, event, state, sent_ms, title, body, created,
                               updated)
VALUES ('out', 'ws', 'inc', 'ch', 'opened', 'sent', 12, 'API is down', '{}', 12, 12);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage16")
	if err != nil || result.From != 20 || result.To != latestMigration(t) || result.Snapshot == "" {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		`notification_channels WHERE id='ch' AND workspace_id='ws' AND name='Ops' AND type='webhook' AND enabled=0
			AND is_default=1 AND config='v1:sealed' AND last_status='failed' AND last_error='webhook: HTTP 500'
			AND last_sent_ms=7 AND created=2 AND updated=3 AND lang='ru' AND tz='Europe/Berlin'`,
		"alert_rule_channels WHERE rule_id='rule' AND channel_id='ch'",
		"incidents WHERE id='inc' AND acked=1 AND acked_by=''",
		"notifications_log WHERE id='out' AND channel_id='ch' AND ref=''",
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
	for _, kind := range []string{"slack", "discord", "googlechat", "pushover"} {
		if err := d.Write(ctx, func(tx *Tx) error {
			return execSQL(ctx, tx, "INSERT INTO notification_channels (id, name, type, config, created, updated) VALUES ('"+
				kind+"', 'n', '"+kind+"', '', 1, 1)")
		}); err != nil {
			t.Errorf("type %s refused: %v", kind, err)
		}
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO notification_channels (id, name, type, config, created, updated) VALUES ('x', 'n', 'teams', '', 1, 1)")
	}); err == nil {
		t.Error("an unknown type was allowed")
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "DELETE FROM notification_channels WHERE id='ch'")
	}); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{
		"alert_rule_channels WHERE channel_id='ch'",
		"notifications_log WHERE id='out' AND channel_id IS NOT NULL",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: count=%d after the channel was deleted, %v", where, n, err)
		}
	}
	assertGoldenSchema(ctx, t, d.Reader())
}
