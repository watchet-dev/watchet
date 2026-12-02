package api

import (
	"math"
	"net/http"
	"net/url"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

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

var deliveryEvents = []string{"opened", "escalated", "resolved", "reminder", "point", "test", "summary"}

// one returns the single value of a query parameter; repeated values are a bad request.
func one(query url.Values, name string) (string, bool, error) {
	values, ok := query[name]
	switch {
	case !ok:
		return "", false, nil
	case len(values) != 1 || values[0] == "":
		return "", false, fault(http.StatusBadRequest, "bad_request", "invalid filter "+name)
	}
	return values[0], true, nil
}

func (a *Routes) listDeliveries(w http.ResponseWriter, r *http.Request) error {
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
	where := `workspace_id IS ? AND (created < ? OR created = ? AND id < ?)`
	args := []any{s.id, before, before, id}
	for _, filter := range []struct{ name, column string }{{"incident", "incident_id"}, {"channel", "channel_id"}, {"event", "event"}} {
		value, ok, err := one(query, filter.name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if filter.name == "event" && !slices.Contains(deliveryEvents, value) {
			return fault(http.StatusBadRequest, "bad_request", "invalid filter event")
		}
		where += " AND " + filter.column + " = ?"
		args = append(args, value)
	}
	if value, ok, err := one(query, "ok"); err != nil {
		return err
	} else if ok {
		switch value {
		case "true":
			where += " AND state = 'sent'"
		case "false":
			where += " AND state <> 'sent'"
		default:
			return fault(http.StatusBadRequest, "bad_request", "invalid filter ok")
		}
	}
	rows, err := a.DB.Reader().QueryContext(ctx, `SELECT id, incident_id, channel_id, event, state, error, attempts,
		next_attempt_ms, sent_ms, title, created FROM notifications_log WHERE `+where+`
		ORDER BY created DESC, id DESC LIMIT ?`, append(args, page.Limit+1)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var items []Delivery
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.IncidentID, &d.ChannelID, &d.Event, &d.State, &d.Error, &d.Attempts,
			&d.NextAttemptMS, &d.SentMS, &d.Title, &d.Created); err != nil {
			return err
		}
		d.OK = d.State == "sent"
		items = append(items, d)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return httpx.WritePage(w, page, items, func(d Delivery) []any { return []any{d.Created, d.ID} })
}
