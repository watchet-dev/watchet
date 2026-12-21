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

func pruneSends(ctx context.Context, tx *db.Tx, before time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM email_sends WHERE sent_ms <= ?`, before.UnixMilli())
	return err
}

func insertSend(ctx context.Context, tx *db.Tx, id string, workspaceID *string, recipients int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO email_sends (id, workspace_id, recipients, sent_ms) VALUES (?, ?, ?, ?)`,
		id, workspaceID, recipients, tx.Now().UnixMilli())
	return err
}

func deleteSend(ctx context.Context, tx *db.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM email_sends WHERE id = ?`, id)
	return err
}
