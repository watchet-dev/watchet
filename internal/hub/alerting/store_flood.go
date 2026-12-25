package alerting

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// recent counts the incidents an object left since a time.
type recent struct {
	kind int    // of the event's kind
	same int    // of the event's condition
	last string // the newest of the same condition
}

func recentIncidents(ctx context.Context, q db.Querier, event Event, key string, since time.Time) (recent, error) {
	var r recent
	err := q.QueryRowContext(ctx, `
		SELECT count(*), count(*) FILTER (WHERE dedupe_key = ?1), coalesce(max(id) FILTER (WHERE dedupe_key = ?1), '')
		FROM incidents WHERE source_type = ?2 AND source_id = ?3 AND started_ms > ?4 AND kind = ?5
			AND +workspace_id IS ?6`,
		key, event.SourceType, event.SourceID, since.UnixMilli(), event.Kind, scopeID(event.WorkspaceID)).
		Scan(&r.kind, &r.same, &r.last)
	return r, err
}

func reopenIncident(ctx context.Context, tx *db.Tx, scope *string, id string, e Event) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		UPDATE incidents SET state = 'open', resolved_ms = NULL, held = 'opened', event_count = event_count + 1,
			last_seen_ms = ?, last_reason = ?, value = ?, severity = ?, source_name = ?, url = ?, acked = 0, acked_by = '',
			updated = ?
		WHERE workspace_id IS ? AND id = ? AND state = 'resolved'`,
		now, e.Reason, e.Value, e.Severity, e.SourceName, e.URL, now, scope, id)
	return err
}

// channelName is empty for a channel that is gone.
func channelName(ctx context.Context, q db.Querier, scope *string, id string) (string, error) {
	names, err := queryStrings(ctx, q, "SELECT name FROM notification_channels WHERE workspace_id IS ? AND id = ?", scope, id)
	if err != nil || len(names) == 0 {
		return "", err
	}
	return names[0], nil
}
