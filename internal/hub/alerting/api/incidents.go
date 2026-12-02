package api

import (
	"database/sql"
	"errors"
	"math"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// Incident is the API view of an incident.
type Incident struct {
	ID         string   `json:"id"`
	SourceType string   `json:"source_type"`
	SourceID   string   `json:"source_id"`
	DetailID   string   `json:"detail_id"`
	SourceName string   `json:"source_name"`
	Kind       string   `json:"kind"`
	RuleID     *string  `json:"rule_id"`
	Severity   string   `json:"severity"`
	State      string   `json:"state"`
	Point      bool     `json:"point"`
	Cause      string   `json:"cause"`
	LastReason string   `json:"last_reason"`
	URL        string   `json:"url"`
	Value      *float64 `json:"value"`
	StartedMS  int64    `json:"started_ms"`
	ResolvedMS *int64   `json:"resolved_ms"`
	LastSeenMS int64    `json:"last_seen_ms"`
	EventCount int      `json:"event_count"`
	Acked      bool     `json:"acked"`
}

const incidentColumns = `id, source_type, source_id, detail_id, source_name, kind, rule_id, severity, state, point,
	cause, last_reason, url, value, started_ms, resolved_ms, last_seen_ms, event_count, acked`

func scanIncident(row interface{ Scan(...any) error }) (Incident, error) {
	var i Incident
	err := row.Scan(&i.ID, &i.SourceType, &i.SourceID, &i.DetailID, &i.SourceName, &i.Kind, &i.RuleID, &i.Severity,
		&i.State, &i.Point, &i.Cause, &i.LastReason, &i.URL, &i.Value, &i.StartedMS, &i.ResolvedMS, &i.LastSeenMS,
		&i.EventCount, &i.Acked)
	return i, err
}

func readIncident(r *http.Request, q db.Querier, s scope, id string) (Incident, error) {
	i, err := scanIncident(q.QueryRowContext(r.Context(), `SELECT `+incidentColumns+` FROM incidents
		WHERE workspace_id IS ? AND id = ?`, s.id, id))
	if errors.Is(err, sql.ErrNoRows) {
		return i, db.ErrNotFound
	}
	return i, err
}

func (a *Routes) listIncidents(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	before, id := int64(math.MaxInt64), ""
	if page.HasCursor() {
		if err := page.DecodeCursor(&before, &id); err != nil {
			return err
		}
	}
	ctx := r.Context()
	s := scopeOf(ctx)
	query := r.URL.Query()
	where := `workspace_id IS ? AND (started_ms < ? OR started_ms = ? AND id < ?)`
	args := []any{s.id, before, before, id}
	for _, filter := range []string{"state", "source_type", "source_id", "kind"} {
		value, ok, err := one(query, filter)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if filter == "state" && value != "open" && value != "resolved" {
			return fault(http.StatusBadRequest, "bad_request", "invalid filter state")
		}
		where += " AND " + filter + " = ?"
		args = append(args, value)
	}
	rows, err := a.DB.Reader().QueryContext(ctx, `SELECT `+incidentColumns+` FROM incidents WHERE `+where+`
		ORDER BY started_ms DESC, id DESC LIMIT ?`, append(args, page.Limit+1)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var items []Incident
	for rows.Next() {
		i, err := scanIncident(rows)
		if err != nil {
			return err
		}
		items = append(items, i)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return httpx.WritePage(w, page, items, func(i Incident) []any { return []any{i.StartedMS, i.ID} })
}

func (a *Routes) getIncident(w http.ResponseWriter, r *http.Request) error {
	i, err := readIncident(r, a.DB.Reader(), scopeOf(r.Context()), r.PathValue("id"))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, i)
}

type ackMeta struct {
	Kind string `json:"kind"`
}

func (a *Routes) ackIncident(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	s := scopeOf(ctx)
	id := r.PathValue("id")
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, s.ack, s.target); err != nil {
			return err
		}
		i, err := readIncident(r, tx, s, id)
		if err != nil {
			return err
		}
		if i.Acked {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE incidents SET acked = 1, updated = ? WHERE id = ?", tx.Now().UnixMilli(), id); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "incident.ack", WorkspaceID: s.id, TargetType: "incident", TargetID: id,
			Meta: ackMeta{i.Kind},
		})
	})
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, struct {
		ID    string `json:"id"`
		Acked bool   `json:"acked"`
	}{id, true})
}
