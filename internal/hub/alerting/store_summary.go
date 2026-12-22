package alerting

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Problem is an open incident as the dashboard shows it.
type Problem struct {
	IncidentID string `json:"incident_id"`
	SourceType string `json:"source_type"`
	SourceID   string `json:"source_id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Severity   string `json:"severity"`
	StartedMS  int64  `json:"started_ms"`
	Reason     string `json:"reason"`
	URL        string `json:"url"`
}

// Notice is a mandatory point alert that has reached no channel.
type Notice struct {
	IncidentID string `json:"incident_id"`
	Kind       string `json:"kind"`
	At         int64  `json:"at"`
	Reason     string `json:"reason"`
}

// Delivery is one notifications_log row without its body.
type Delivery struct {
	ID            string  `json:"id"`
	IncidentID    *string `json:"incident_id"`
	ChannelID     *string `json:"channel_id"`
	Event         string  `json:"event"`
	State         string  `json:"state"`
	OK            bool    `json:"ok"`
	Error         string  `json:"error"`
	Attempts      int     `json:"attempts"`
	NextAttemptMS *int64  `json:"next_attempt_ms"`
	SentMS        *int64  `json:"sent_ms"`
	Title         string  `json:"title"`
	Created       int64   `json:"created"`
}

// DeliveryColumns are the columns ScanDelivery reads, in order.
const DeliveryColumns = `id, incident_id, channel_id, event, state, error, attempts, next_attempt_ms, sent_ms, title, created`

// ScanDelivery reads one row selected with DeliveryColumns.
func ScanDelivery(row interface{ Scan(...any) error }) (Delivery, error) {
	var d Delivery
	err := row.Scan(&d.ID, &d.IncidentID, &d.ChannelID, &d.Event, &d.State, &d.Error, &d.Attempts,
		&d.NextAttemptMS, &d.SentMS, &d.Title, &d.Created)
	d.OK = d.State == "sent"
	return d, err
}

// Problems returns the open incidents of a workspace: critical first, then warning, then info, newest first.
func Problems(ctx context.Context, q db.Querier, workspaceID string, limit int) ([]Problem, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, source_type, source_id, source_name, kind, severity, started_ms,
		last_reason, url FROM incidents WHERE workspace_id = ? AND state = 'open'
		ORDER BY CASE severity WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 ELSE 2 END, started_ms DESC, id DESC
		LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Problem{}
	for rows.Next() {
		var p Problem
		if err := rows.Scan(&p.IncidentID, &p.SourceType, &p.SourceID, &p.Name, &p.Kind, &p.Severity, &p.StartedMS,
			&p.Reason, &p.URL); err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// RecentDeliveries returns the newest notification rows of a workspace.
func RecentDeliveries(ctx context.Context, q db.Querier, workspaceID string, limit int) ([]Delivery, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+DeliveryColumns+` FROM notifications_log WHERE workspace_id = ?
		ORDER BY created DESC, id DESC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Delivery{}
	for rows.Next() {
		d, err := ScanDelivery(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, d)
	}
	return items, rows.Err()
}

// NoticeWindow is how long a mandatory point that reached no channel shows on the dashboard (S1-DSH-3); pruning
// keeps such incidents at least this long.
const NoticeWindow = 30 * 24 * time.Hour

// Notices returns the mandatory point incidents since since of which no message was delivered (S1-ENG-13).
func (e *Engine) Notices(ctx context.Context, q db.Querier, workspaceID string, since time.Time) ([]Notice, error) {
	var kinds []any
	for _, k := range e.order {
		if k.Mandatory {
			kinds = append(kinds, k.Name)
		}
	}
	items := []Notice{}
	if len(kinds) == 0 {
		return items, nil
	}
	marks := "?"
	for range kinds[1:] {
		marks += ", ?"
	}
	args := append([]any{workspaceID, since.UnixMilli()}, kinds...)
	rows, err := q.QueryContext(ctx, `SELECT id, kind, started_ms, last_reason FROM incidents
		WHERE workspace_id = ? AND point = 1 AND started_ms >= ? AND kind IN (`+marks+`)
		AND delivered_ms IS NULL
		ORDER BY started_ms DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n Notice
		if err := rows.Scan(&n.IncidentID, &n.Kind, &n.At, &n.Reason); err != nil {
			return nil, err
		}
		items = append(items, n)
	}
	return items, rows.Err()
}
