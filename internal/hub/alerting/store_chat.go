package alerting

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// pressedIncident is what a button press needs of its incident.
type pressedIncident struct {
	state, kind, sourceType, sourceID string
	acked                             bool
}

func readPressedIncident(ctx context.Context, q db.Querier, scope *string, id string) (pressedIncident, error) {
	var i pressedIncident
	err := q.QueryRowContext(ctx, `SELECT state, kind, source_type, source_id, acked FROM incidents
		WHERE workspace_id IS ? AND id = ?`, scope, id).Scan(&i.state, &i.kind, &i.sourceType, &i.sourceID, &i.acked)
	if errors.Is(err, sql.ErrNoRows) {
		return pressedIncident{}, db.ErrNotFound
	}
	return i, err
}

// ackFromChat acknowledges an incident and keeps who did it in a chat (S16-TG-3).
func ackFromChat(ctx context.Context, tx *db.Tx, id, by string) error {
	_, err := tx.ExecContext(ctx, "UPDATE incidents SET acked = 1, acked_by = ?, updated = ? WHERE id = ? AND acked = 0",
		by, tx.Now().UnixMilli(), id)
	return err
}
