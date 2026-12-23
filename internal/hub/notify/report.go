package notify

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const reportEvent = "report"

// QueueReport adds an uptime report to a channel's outbox; it is sent and retried like an alert (S21-SCH-3).
func (s *Sender) QueueReport(ctx context.Context, tx *db.Tx, workspaceID, channelID, reportID string, m Message) error {
	m.Event = reportEvent
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	d := delivery{id: db.NewID(s.clock), workspaceID: &workspaceID, channelID: &channelID, event: reportEvent, title: m.Title, body: string(body)}
	if err := insertStandalone(ctx, tx, d, tx.Now()); err != nil {
		return err
	}
	if err := linkReport(ctx, tx, d, reportID); err != nil {
		return err
	}
	tx.AfterCommit(s.Wake)
	return nil
}
