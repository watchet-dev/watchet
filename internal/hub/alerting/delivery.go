package alerting

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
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
	Lang     string            `json:"lang,omitempty"` // the channel's language; "" in messages stored before Stage 9
	// Source and Incident describe the incident a message is about, for webhooks (S15-WH-3); nil for a test, a
	// summary and messages stored before Stage 15.
	Source   *MessageSource   `json:"source,omitempty"`
	Incident *MessageIncident `json:"incident,omitempty"`
	// About is the SourceKey that every alert folded into a summary shares, "" when they are about several objects.
	About string `json:"about,omitempty"`
	// Report is the full list of an uptime report. The sender reads it when it sends: a stored message is too short for it.
	Report *Attachment `json:"-"`
}

// Attachment is the full list of an uptime report as a file and as data (S21-SCH-3).
type Attachment struct {
	Name string          `json:"name"`
	CSV  string          `json:"csv"`
	Data json.RawMessage `json:"data"`
}

// SourceKey names the object the message is about, "" for a test, a summary and messages stored before Stage 15.
func (m Message) SourceKey() string {
	if m.Source == nil {
		return ""
	}
	return m.Source.Type + ":" + m.Source.ID
}

// ShareKey names the object whose share of a limit the message uses (S15-LIM-4): a summary about one object uses that
// object's, or folding its alerts would lift them out of the share.
func (m Message) ShareKey() string {
	if m.About != "" {
		return m.About
	}
	return m.SourceKey()
}

// MessageSource is the object an incident is about.
type MessageSource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MessageIncident is the incident a message is about; ResolvedAt is set on its recovery message only.
type MessageIncident struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	StartedAt  time.Time  `json:"started_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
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
	if m.Source != nil {
		source := *m.Source
		source.Name = truncate(source.Name, 200)
		m.Source = &source
	}
	for {
		body, err := json.Marshal(m)
		if err != nil || len(body) <= 4096 {
			return m.Title, string(body), err
		}
		over := len(body) - 4096
		switch {
		case m.Body != "":
			m.Body = truncate(m.Body, max(0, len(m.Body)-over))
		case m.URL != "":
			m.URL = truncate(m.URL, max(0, len(m.URL)-over))
		default:
			// Only the webhook's context is left to give up; the text and its title stay.
			m.Source, m.Incident = nil, nil
		}
	}
}

// draft is what a message about i says before a channel's language and time zone (S9-MSG-1).
type draft struct {
	alert    alerttext.Alert
	url      string
	source   *MessageSource
	incident *MessageIncident
}

func (e *Engine) draft(ctx context.Context, q db.Querier, scope *string, i incident, event string, now time.Time) (draft, error) {
	a := alerttext.Alert{
		Event: event, Kind: i.Kind, Name: i.SourceName, Detail: i.DetailID, Severity: string(i.Severity), Reason: i.Reason,
		Started: time.UnixMilli(i.StartedMS), At: now,
	}
	if scope != nil {
		w, err := workspaces.ByID(ctx, q, *scope)
		if err != nil {
			return draft{}, err
		}
		a.Workspace = w.Name
	}
	base := ""
	if e.publicURL != nil {
		base = strings.TrimRight(e.publicURL(), "/")
	}
	d := draft{alert: a, url: base + i.URL}
	if i.ID != "" {
		d.source = &MessageSource{Type: i.SourceType, ID: i.SourceID, Name: i.SourceName}
		d.incident = &MessageIncident{ID: i.ID, Kind: i.Kind, StartedAt: a.Started.UTC()}
		if event == "resolved" {
			at := now.UTC()
			d.incident.ResolvedAt = &at
		}
	}
	return d, nil
}

// message renders a draft in the language and time zone of one channel.
func (d draft) message(c channel) Message {
	l := alerttext.New(c.Lang, c.TZ)
	title, body := l.Message(d.alert)
	return Message{
		Event: d.alert.Event, Severity: Severity(d.alert.Severity), Title: truncate(title, 200), Body: body,
		URL: d.url, At: d.alert.At.UTC(), Lang: l.Lang(), Source: d.source, Incident: d.incident,
	}
}

func (e *Engine) queue(ctx context.Context, tx *db.Tx, scope *string, i incident, k KindSpec, event string) error {
	r, err := matchRule(ctx, tx, scope, i.Event)
	if err != nil || !r.Enabled && !k.Mandatory {
		return err
	}
	routed, err := e.route(ctx, tx, scope, i, r, k)
	if err != nil || len(routed) == 0 {
		return err
	}
	if event == "reminder" {
		// A channel that still has a message of the incident to send gets no reminder on top of it (S1-ENG-15).
		waiting, err := waitingChannels(ctx, tx, scope, i.ID)
		if err != nil {
			return err
		}
		routed = slices.DeleteFunc(routed, func(c channel) bool { return slices.Contains(waiting, c.ID) })
	}
	// The mute comes last: only a message that would go out without it is held.
	if muted, err := e.muted(ctx, i, k, tx.Now()); err != nil || muted {
		if err != nil || event != "opened" && event != "escalated" {
			return err
		}
		return setHeld(ctx, tx, scope, i.ID, event)
	}
	if covered, err := e.covered(ctx, tx, i.Event, k, tx.Now()); err != nil || covered {
		if err != nil || event == "reminder" {
			return err
		}
		if event == "point" {
			event = "opened"
		}
		return setHeld(ctx, tx, scope, i.ID, event)
	}
	if event == "opened" || event == "escalated" {
		// A check that began inside a window may report only after its end (S20-ALR-4).
		if checked, err := e.rechecked(ctx, tx, i); err != nil {
			return err
		} else if !checked {
			return setHeld(ctx, tx, scope, i.ID, event)
		}
	}
	d, err := e.draft(ctx, tx, scope, i, event, tx.Now())
	if err != nil {
		return err
	}
	for _, c := range routed {
		if event != "point" {
			if err := skipRecovery(ctx, tx, scope, dedupeKey(i.Event), c.ID); err != nil {
				return err
			}
		}
		if err := e.enqueue(ctx, tx, scope, i.ID, c.ID, d.message(c)); err != nil {
			return err
		}
	}
	return e.notified(ctx, tx, scope, i.ID)
}

func (e *Engine) muted(ctx context.Context, i incident, k KindSpec, now time.Time) (bool, error) {
	resolver := e.sources[i.SourceType]
	if resolver == nil || k.Mandatory {
		return false, nil
	}
	until, err := resolver.MutedUntil(ctx, i.SourceID)
	return until.After(now), err
}

// release sends the message a mute or a maintenance window held back once it is over (S1-ENG-12, S20-ALR-1). The mark
// is cleared even when the message no longer has where to go, so a rule or a channel enabled later does not announce
// an old incident.
func (e *Engine) release(ctx context.Context, tx *db.Tx, i incident) error {
	k, active, err := e.validate(ctx, tx, &i.Event, false)
	if err != nil || !active {
		return err
	}
	if waiting, err := e.waits(ctx, tx, i, k); err != nil || waiting {
		return err
	}
	if checked, err := e.rechecked(ctx, tx, i); err != nil || !checked {
		return err
	}
	scope := scopeID(i.WorkspaceID)
	if err := setHeld(ctx, tx, scope, i.ID, ""); err != nil {
		return err
	}
	return e.queue(ctx, tx, scope, i, k, i.Held)
}

func (e *Engine) route(ctx context.Context, q db.Querier, scope *string, i incident, r rule, k KindSpec) ([]channel, error) {
	var selected []string
	if r.ID != "" {
		ids, err := ruleChannels(ctx, q, scope, r.ID)
		if err != nil {
			return nil, err
		}
		selected = ids
	}
	if resolver := e.sources[i.SourceType]; len(selected) == 0 && resolver != nil {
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
	var routed, defaults []channel
	for _, c := range channels {
		if c.Default {
			defaults = append(defaults, c)
		}
		// The default channels get every mandatory notice, so no rule can keep one from the team (S1-ENG-11).
		if c.Default && k.Mandatory || slices.Contains(selected, c.ID) {
			routed = append(routed, c)
		}
	}
	if len(routed) == 0 {
		// Nobody chose silence by turning off a channel: that is what turning off the rule is for.
		routed = defaults
	}
	switch {
	case k.Relay:
		return relay(channels, routed, i.SourceID), nil
	case len(routed) == 0 && k.Mandatory:
		return channels, nil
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
	if i.Held == "opened" {
		// Nobody has heard that it opened, or opened again (S1-ENG-12, S1-ENG-19).
		return nil
	}
	routes, err := recoveryChannels(ctx, tx, scope, i.ID)
	if err != nil {
		return err
	}
	d, err := e.draft(ctx, tx, scope, i, "resolved", tx.Now())
	if err != nil {
		return err
	}
	for _, r := range routes {
		if r.Pending {
			if err := skipPending(ctx, tx, scope, i.ID, r.ID); err != nil {
				return err
			}
		}
		if err := e.enqueue(ctx, tx, scope, i.ID, r.ID, d.message(r.channel)); err != nil {
			return err
		}
	}
	if len(routes) > 0 {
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
