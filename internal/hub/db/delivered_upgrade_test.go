package db

import (
	"path/filepath"
	"testing"
)

// TestS1_DSH_3_DeliveredUpgrade fills delivered_ms from the outbox: an incident with a sent message, or whose rows
// are pruned already, counts as delivered; one whose sends all failed does not.
func TestS1_DSH_3_DeliveredUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	const before = 24 // the last migration before 0025_delivery_limits.sql
	if err := d.migrateTo(ctx, before); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('w', 'W', 'ww', 1, 1);
INSERT INTO incidents (id, workspace_id, source_type, source_id, kind, severity, state, point, dedupe_key, url,
    started_ms, resolved_ms, last_seen_ms, last_notified_ms, created, updated) VALUES
    ('sent', 'w', 'workspace', 'w', 'notice', 'info', 'resolved', 1, 'a', '/', 5, 5, 5, 5, 5, 5),
    ('pruned', 'w', 'workspace', 'w', 'notice', 'info', 'resolved', 1, 'b', '/', 5, 5, 5, 5, 5, 5),
    ('failed', 'w', 'workspace', 'w', 'notice', 'info', 'resolved', 1, 'c', '/', 5, 5, 5, 5, 5, 5),
    ('nobody', 'w', 'workspace', 'w', 'notice', 'info', 'resolved', 1, 'd', '/', 5, 5, 5, NULL, 5, 5);
INSERT INTO notifications_log (id, workspace_id, incident_id, event, state, title, body, sent_ms, created, updated) VALUES
    ('1', 'w', 'sent', 'point', 'failed', 't', '{}', NULL, 5, 5),
    ('2', 'w', 'sent', 'point', 'sent', 't', '{}', 6, 5, 5),
    ('3', 'w', 'failed', 'point', 'failed', 't', '{}', NULL, 5, 5);
INSERT INTO email_sends (id, workspace_id, recipients, sent_ms) VALUES ('e', 'w', 1, 5);`)
	}); err != nil {
		t.Fatal(err)
	}
	if result, err := d.Migrate(ctx, dir, "delivered"); err != nil || result.From != before || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	for _, where := range []string{
		"incidents WHERE id IN ('sent', 'pruned') AND delivered_ms = 5 HAVING count(*) = 2",
		"incidents WHERE id IN ('failed', 'nobody') AND delivered_ms IS NULL HAVING count(*) = 2",
		"email_sends WHERE id = 'e' AND source = '' HAVING count(*) = 1",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil {
			t.Errorf("%s: %v", where, err)
		}
	}
}
