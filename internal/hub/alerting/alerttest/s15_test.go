package alerttest_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

// TestS15_WH_3_StoredMessageNamesSourceAndIncident checks that a queued message carries what a webhook payload
// reports: the source, and the incident with its resolve time on the recovery.
func TestS15_WH_3_StoredMessageNamesSourceAndIncident(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	client := h.Login(apptest.AdminEmail, apptest.Password)
	ws := h.Read(t, `SELECT id FROM workspaces WHERE slug = 'ws'`)[0]["id"].(string)
	now := h.Clock().Now().UnixMilli()
	h.Exec(t, `INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated)
		VALUES (?, ?, 'Hook', 'webhook', '{}', ?, ?)`, db.NewID(h.Clock()), ws, now, now)
	if res := client.Do("POST", base+"open", openBody()); res.Status() != 200 {
		t.Fatalf("open: %d %s", res.Status(), res.Code())
	}
	// The opening message went out, so the resolve sends a recovery.
	h.Exec(t, `UPDATE notifications_log SET state = 'sent', error = '', next_attempt_ms = NULL, sent_ms = ?`, now)
	h.Clock().Advance(5 * time.Minute)
	if res := client.Do("POST", base+"resolve", openBody()); res.Status() != 200 {
		t.Fatalf("resolve: %d", res.Status())
	}
	incident := h.Read(t, `SELECT id, started_ms FROM incidents`)[0]
	rows := h.Read(t, `SELECT event, body FROM notifications_log ORDER BY created, id`)
	if len(rows) != 2 {
		t.Fatalf("rows = %v", rows)
	}
	for _, row := range rows {
		var m alerting.Message
		if err := json.Unmarshal([]byte(row["body"].(string)), &m); err != nil {
			t.Fatal(err)
		}
		if m.Source == nil || *m.Source != (alerting.MessageSource{Type: "test", ID: "src1", Name: "Source"}) {
			t.Fatalf("%s source = %+v", row["event"], m.Source)
		}
		i := m.Incident
		if i == nil || i.ID != incident["id"] || i.Kind != "test_down" || i.StartedAt.UnixMilli() != incident["started_ms"] {
			t.Fatalf("%s incident = %+v", row["event"], i)
		}
		if (row["event"] == "resolved") != (i.ResolvedAt != nil) {
			t.Fatalf("%s resolved_at = %v", row["event"], i.ResolvedAt)
		}
		if i.ResolvedAt != nil && i.ResolvedAt.Sub(i.StartedAt) != 5*time.Minute {
			t.Fatalf("lasted %s", i.ResolvedAt.Sub(i.StartedAt))
		}
	}
}
