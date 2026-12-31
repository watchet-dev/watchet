package email

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// window is the span a daily email limit counts (S15-LIM-1).
const window = 24 * time.Hour

// sent is the number of emails reserved since a time: across the hub for a nil workspace, else of one workspace.
func sent(ctx context.Context, q db.Querier, workspaceID *string, since time.Time) (int64, error) {
	var n int64
	query := `SELECT coalesce(sum(recipients), 0) FROM email_sends WHERE sent_ms > ?`
	args := []any{since.UnixMilli()}
	if workspaceID != nil {
		query += ` AND workspace_id = ?`
		args = append(args, *workspaceID)
	}
	err := q.QueryRowContext(ctx, query, args...).Scan(&n)
	return n, err
}

// sentByWorkspaces is the number of emails all workspaces reserved since a time, without the hub's own.
func sentByWorkspaces(ctx context.Context, q db.Querier, since time.Time) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT coalesce(sum(recipients), 0) FROM email_sends
		WHERE sent_ms > ? AND workspace_id IS NOT NULL`, since.UnixMilli()).Scan(&n)
	return n, err
}

// sentAbout is the number of emails one workspace reserved since a time for messages about one object.
func sentAbout(ctx context.Context, q db.Querier, workspaceID, source string, since time.Time) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT coalesce(sum(recipients), 0) FROM email_sends
		WHERE workspace_id = ? AND sent_ms > ? AND source = ?`, workspaceID, since.UnixMilli(), source).Scan(&n)
	return n, err
}

func pruneSends(ctx context.Context, tx *db.Tx, before time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM email_sends WHERE sent_ms <= ?`, before.UnixMilli())
	return err
}

func insertSend(ctx context.Context, tx *db.Tx, id string, workspaceID *string, source string, recipients int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO email_sends (id, workspace_id, source, recipients, sent_ms) VALUES (?, ?, ?, ?, ?)`,
		id, workspaceID, source, recipients, tx.Now().UnixMilli())
	return err
}

func deleteSend(ctx context.Context, tx *db.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM email_sends WHERE id = ?`, id)
	return err
}

// announced reports whether the last message the channel of a delivery got about the same incident said that it goes on.
// An incident that opens again keeps the messages of its earlier end.
func announced(ctx context.Context, q db.Querier, delivery string) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT coalesce((SELECT earlier.event <> 'resolved'
		FROM notifications_log d JOIN notifications_log earlier
		ON earlier.incident_id = d.incident_id AND earlier.channel_id = d.channel_id
		WHERE d.id = ? AND earlier.state = 'sent' ORDER BY earlier.created DESC, earlier.id DESC LIMIT 1), 0)`, delivery).Scan(&found)
	return found, err
}
