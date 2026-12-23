package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

// Notifier posts JSON v1 to a channel's URL.
type Notifier struct {
	clients notify.Clients
	clock   clock.Clock
}

// New builds a webhook notifier on the hub's egress clients.
func New(clients notify.Clients, c clock.Clock) *Notifier {
	return &Notifier{clients: clients, clock: c}
}

// Kind identifies the webhook channel type.
func (*Notifier) Kind() string { return "webhook" }

// Payload is JSON v1 (S15-WH-3), documented in docs/webhooks.md.
type Payload struct {
	Version    int                     `json:"version"`
	Event      string                  `json:"event"`
	Severity   string                  `json:"severity"`
	Title      string                  `json:"title"`
	Body       string                  `json:"body"`
	URL        string                  `json:"url"`
	Source     *alerting.MessageSource `json:"source"`
	Incident   *Incident               `json:"incident"`
	DeliveryID string                  `json:"delivery_id"`
	SentAt     string                  `json:"sent_at"`
	// Report is the full list of an uptime report (S21-SCH-3).
	Report json.RawMessage `json:"report,omitempty"`
}

// Incident is the incident part of a payload; ResolvedAt and DurationS are null while it is open.
type Incident struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	StartedAt  string  `json:"started_at"`
	ResolvedAt *string `json:"resolved_at"`
	DurationS  *int64  `json:"duration_s"`
}

// Event names a message's event in a payload.
func Event(event string) string {
	switch event {
	case "test", "summary", "report":
		return event
	default:
		return "incident." + event
	}
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// NewPayload builds the payload of one send at the given time.
func NewPayload(m notify.Message, now time.Time) Payload {
	p := Payload{
		Version: 1, Event: Event(m.Event), Severity: string(m.Severity), Title: m.Title, Body: m.Body, URL: m.URL,
		Source: m.Source, DeliveryID: m.Fields["delivery_id"], SentAt: stamp(now),
	}
	if p.Severity == "" {
		p.Severity = string(alerting.Info)
	}
	if m.Report != nil {
		p.Report = m.Report.Data
	}
	if i := m.Incident; i != nil {
		p.Incident = &Incident{ID: i.ID, Kind: i.Kind, StartedAt: stamp(i.StartedAt)}
		if i.ResolvedAt != nil {
			resolved := stamp(*i.ResolvedAt)
			duration := int64(i.ResolvedAt.Sub(i.StartedAt) / time.Second)
			p.Incident.ResolvedAt, p.Incident.DurationS = &resolved, &duration
		}
	}
	return p
}

// Sign is the X-Watchet-Signature value of a body: sha256=<hex HMAC-SHA256 with the secret as the key>.
func Sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Send posts one message (S15-WH-3, S15-WH-4).
func (n *Notifier) Send(ctx context.Context, raw json.RawMessage, m notify.Message) error {
	c, err := Parse(raw)
	if err != nil {
		return errors.New("webhook: the channel settings cannot be read")
	}
	now := n.clock.Now()
	p := NewPayload(m, now)
	body, err := json.Marshal(p)
	if err != nil {
		return errors.New("webhook: could not encode the message")
	}
	client, err := notify.HTTPClient(ctx, n.clients)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, c.Method, c.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("webhook: could not create the request")
	}
	for name, value := range c.Headers {
		req.Header.Set(name, value)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Watchet")
	req.Header.Set("X-Watchet-Event", p.Event)
	if p.DeliveryID != "" {
		req.Header.Set("X-Watchet-Delivery", p.DeliveryID)
	}
	req.Header.Set("X-Watchet-Signature", Sign(c.Secret, body))
	resp, err := client.Do(req)
	if err != nil {
		return clean(notify.Unreachable("webhook", err), c)
	}
	defer resp.Body.Close()
	return notify.Answer(resp, "webhook", now)
}

// clean removes the header values and the URL's query from an error text; the sender masks the whole URL.
func clean(err error, c Config) error {
	if err == nil {
		return nil
	}
	pairs := make([]string, 0, 2*len(c.Headers)+2)
	for _, value := range c.Headers {
		if value != "" {
			pairs = append(pairs, value, "***")
		}
	}
	if _, query, ok := strings.Cut(c.URL, "?"); ok && query != "" {
		pairs = append(pairs, query, "***")
	}
	text := strings.NewReplacer(pairs...).Replace(err.Error())
	if text == err.Error() {
		return err
	}
	return &cleaned{text: text, err: err}
}

type cleaned struct {
	text string
	err  error
}

func (e *cleaned) Error() string { return e.text }
func (e *cleaned) Unwrap() error { return e.err }
