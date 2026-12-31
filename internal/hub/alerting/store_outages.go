package alerting

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// Outage is an incident during which its object was down or degraded, without its technical reason (S21-INC-1).
type Outage struct {
	ID       string
	Object   windows.Object
	Degraded bool
	StartMS  int64
	EndMS    *int64
}

// Outages returns the open outages of the objects and those that ended since a time, the open ones first, then
// the latest. Certificates, thresholds, backups and errors do not take an object down.
func Outages(ctx context.Context, q db.Querier, ws string, objects []windows.Object, since int64) ([]Outage, error) {
	encoded, err := json.Marshal(objects)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT i.id,i.source_type,i.source_id,i.kind='site_degraded',i.started_ms,i.resolved_ms
 FROM incidents i JOIN json_each(?) o ON i.source_type=o.value->>'type' AND i.source_id=o.value->>'id'
 WHERE i.workspace_id=? AND i.kind IN ('site_down','site_degraded','heartbeat_down','server_offline')
 AND (i.state='open' OR i.resolved_ms>=?) ORDER BY i.state='open' DESC,i.started_ms DESC,i.id DESC LIMIT 500`, string(encoded), ws, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Outage
	for rows.Next() {
		var o Outage
		if err := rows.Scan(&o.ID, &o.Object.Type, &o.Object.ID, &o.Degraded, &o.StartMS, &o.EndMS); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// IncidentExists returns db.ErrNotFound for an incident that is not the workspace's.
func IncidentExists(ctx context.Context, q db.Querier, ws, id string) error {
	var found bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM incidents WHERE workspace_id=? AND id=?)", ws, id).Scan(&found)
	if err == nil && !found {
		err = db.ErrNotFound
	}
	return err
}
