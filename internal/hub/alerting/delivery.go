package alerting

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Message is the immutable payload stored when the engine queues a delivery.
type Message struct {
	Event    string            `json:"event"`
	Severity Severity          `json:"severity"`
	Title    string            `json:"title"`
	Body     string            `json:"body"`
	URL      string            `json:"url"`
	Fields   map[string]string `json:"fields,omitempty"`
	At       time.Time         `json:"at"`
}

func truncate(s string, limit int) string {
	s = strings.ToValidUTF8(s, "�")
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

func renderMessage(m Message) (string, string, error) {
	m.Title = truncate(m.Title, 200)
	for {
		body, err := json.Marshal(m)
		if err != nil || len(body) <= 4096 {
			return m.Title, string(body), err
		}
		over := len(body) - 4096
		if m.Body != "" {
			m.Body = truncate(m.Body, max(0, len(m.Body)-over))
		} else {
			m.URL = truncate(m.URL, max(0, len(m.URL)-over))
		}
	}
}

func (e *Engine) message(i incident, event string, now time.Time, combined bool) Message {
	name := i.SourceName
	if name == "" {
		name = i.Kind
	}
	title := name
	body := i.Reason
	switch event {
	case "opened":
		title += " opened"
	case "escalated":
		title += " escalated"
	case "reminder":
		title += " remains open"
	case "resolved":
		title += " recovered"
		start := time.UnixMilli(i.StartedMS).UTC()
		duration := now.Sub(start).Round(time.Second).String()
		if combined {
			body = fmt.Sprintf("Was down %s–%s (%s), recovered\n%s", start.Format("15:04"), now.UTC().Format("15:04"), duration, body)
		} else {
			body = fmt.Sprintf("Duration: %s\n%s", duration, body)
		}
	}
	base := ""
	if e.publicURL != nil {
		base = strings.TrimRight(e.publicURL(), "/")
	}
	return Message{Event: event, Severity: i.Severity, Title: truncate(title, 200), Body: body, URL: base + i.URL, At: now.UTC()}
}

func (e *Engine) queue(ctx context.Context, tx *db.Tx, scope *string, i incident, k KindSpec, event string) error {
	r, err := matchRule(ctx, tx, scope, i.Event)
	if err != nil || !r.Enabled && !k.Mandatory {
		return err
	}
	resolver := e.sources[i.SourceType]
	if resolver != nil && !k.Mandatory {
		mute, err := resolver.MutedUntil(ctx, i.SourceID)
		if err != nil || mute.After(tx.Now()) {
			return err
		}
	}
	ids, err := e.route(ctx, tx, scope, i, r, resolver, k.Mandatory)
	if err != nil || len(ids) == 0 {
		return err
	}
	m := e.message(i, event, tx.Now(), false)
	for _, id := range ids {
		if err := e.enqueue(ctx, tx, scope, i.ID, id, m); err != nil {
			return err
		}
	}
	return e.notified(ctx, tx, scope, i.ID)
}

func (e *Engine) route(ctx context.Context, q db.Querier, scope *string, i incident, r rule, resolver SourceResolver, mandatory bool) ([]string, error) {
	var selected []string
	if r.ID != "" {
		ids, err := ruleChannels(ctx, q, scope, r.ID)
		if err != nil {
			return nil, err
		}
		selected = ids
	}
	if len(selected) == 0 && resolver != nil {
		ids, err := resolver.Channels(ctx, i.SourceID)
		if err != nil {
			return nil, err
		}
		selected = ids
	}
	channels, err := enabledChannels(ctx, q, scope)
	if err != nil {
		return nil, err
	}
	var routed []string
	for _, c := range channels {
		if len(selected) == 0 && c.Default || slices.Contains(selected, c.ID) {
			routed = append(routed, c.ID)
		}
	}
	if len(routed) == 0 && mandatory {
		for _, c := range channels {
			routed = append(routed, c.ID)
		}
	}
	return routed, nil
}

// resolve closes i; silent (a workspace that is not active) skips every pending message and queues no recovery.
func (e *Engine) resolve(ctx context.Context, tx *db.Tx, scope *string, i incident, silent bool) error {
	if err := updateResolved(ctx, tx, scope, i); err != nil {
		return err
	}
	if silent {
		return skipAllPending(ctx, tx, scope, i.ID)
	}
	routes, err := recoveryChannels(ctx, tx, scope, i.ID)
	if err != nil {
		return err
	}
	queued := false
	for _, r := range routes {
		if r.Pending {
			if err := skipPending(ctx, tx, scope, i.ID, r.ChannelID); err != nil {
				return err
			}
		}
		if r.State != "sent" && r.State != "pending" {
			continue
		}
		if err := e.enqueue(ctx, tx, scope, i.ID, r.ChannelID, e.message(i, "resolved", tx.Now(), r.Pending)); err != nil {
			return err
		}
		queued = true
	}
	if queued {
		return e.notified(ctx, tx, scope, i.ID)
	}
	return nil
}

func (e *Engine) enqueue(ctx context.Context, tx *db.Tx, scope *string, incidentID, channelID string, m Message) error {
	title, body, err := renderMessage(m)
	if err != nil {
		return err
	}
	return insertDelivery(ctx, tx, scope, db.NewID(e.clock), incidentID, channelID, m.Event, title, body)
}

func (e *Engine) notified(ctx context.Context, tx *db.Tx, scope *string, id string) error {
	if err := markNotified(ctx, tx, scope, id); err != nil {
		return err
	}
	if e.wake != nil {
		tx.AfterCommit(e.wake)
	}
	return nil
}
