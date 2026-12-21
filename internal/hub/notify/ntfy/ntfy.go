// Package ntfy sends Watchet notifications to an ntfy server (Stage 15).
package ntfy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"strings"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

// DefaultURL is the public ntfy server a channel uses unless it names another.
const DefaultURL = "https://ntfy.sh"

// Config is an ntfy channel's config (S15-NTFY-1).
type Config struct {
	URL   string `json:"url"`
	Topic string `json:"topic"`
	Token string `json:"token,omitempty"`
}

var (
	// topicPattern is an ntfy topic name.
	topicPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// tokenPattern is an access token: printable ASCII without spaces.
	tokenPattern = regexp.MustCompile(`^[\x21-\x7e]{1,256}$`)
)

// Parse decodes and checks a config, filling in the default server.
func Parse(raw json.RawMessage) (Config, error) {
	var c Config
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return Config{}, notify.Invalid("config", "ntfy: expected an object with url, topic and token")
	}
	if c.URL == "" {
		c.URL = DefaultURL
	}
	c.URL = strings.TrimRight(c.URL, "/")
	if err := notify.CheckURL("url", c.URL, false); err != nil {
		return Config{}, err
	}
	switch {
	case c.Topic == "":
		return Config{}, &notify.ConfigError{Field: "topic", Code: "required", Message: "topic is required"}
	case !topicPattern.MatchString(c.Topic):
		return Config{}, notify.Invalid("topic", "topic: expected 1 to 64 letters, digits, _ or -")
	case c.Token != "" && !tokenPattern.MatchString(c.Token):
		return Config{}, notify.Invalid("token", "token: expected printable characters without spaces")
	}
	return c, nil
}

// Normalize checks a config and returns it as stored, with the default server filled in.
func Normalize(raw json.RawMessage) (json.RawMessage, error) {
	c, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(c)
}

// Merge applies a PATCH to the stored config (S15-CH-1). A stored token goes only to the server it was entered for:
// a PATCH that names another server must send the token again or remove it (S15-NTFY-1).
func Merge(stored json.RawMessage, changes map[string]json.RawMessage) (json.RawMessage, error) {
	before, err := Parse(stored)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(stored, &fields); err != nil {
		return nil, err
	}
	maps.Copy(fields, changes)
	merged, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	after, err := Parse(merged)
	if err != nil {
		return nil, err
	}
	if _, sent := changes["token"]; !sent && after.Token != "" && !notify.SameHost(before.URL, after.URL) {
		return nil, &notify.ConfigError{Field: "token", Code: "reenter", Message: "token: send it again or remove it for the new server"}
	}
	return json.Marshal(after)
}

// View is the config as an API answer shows it (S15-CH-2): the token masked, the topic masked for an observer.
func View(stored json.RawMessage, observer bool) map[string]any {
	c, err := Parse(stored)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{"url": c.URL, "topic": c.Topic}
	if c.Token != "" {
		out["token"] = secrets.Mask(c.Token)
	}
	if observer {
		out["topic"] = secrets.Mask(c.Topic)
	}
	return out
}

// Notifier publishes messages as ntfy JSON.
type Notifier struct {
	clients notify.Clients
	clock   clock.Clock
}

// New builds an ntfy notifier on the hub's egress clients.
func New(clients notify.Clients, c clock.Clock) *Notifier {
	return &Notifier{clients: clients, clock: c}
}

// Kind identifies the ntfy channel type.
func (*Notifier) Kind() string { return "ntfy" }

// Publish is the JSON an ntfy server takes at its root (S15-NTFY-2).
type Publish struct {
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Priority int      `json:"priority"`
	Tags     []string `json:"tags"`
	Click    string   `json:"click,omitempty"`
}

// NewPublish maps a message to ntfy's priority and tags.
func NewPublish(topic string, m notify.Message) Publish {
	p := Publish{Topic: topic, Title: m.Title, Message: m.Body, Click: notify.Link(m.URL), Priority: 3}
	if p.Message == "" {
		p.Message = m.Title
	}
	switch m.Event {
	case "resolved":
		p.Priority, p.Tags = 2, []string{"white_check_mark"}
	case "test":
		p.Tags = []string{"test_tube"}
	case "summary":
		p.Tags = []string{"clipboard"}
	default:
		switch m.Severity {
		case alerting.Critical:
			p.Priority, p.Tags = 5, []string{"rotating_light"}
		case alerting.Warning:
			p.Tags = []string{"warning"}
		default:
			p.Tags = []string{"information_source"}
		}
		if m.Event == "reminder" {
			p.Tags = append(p.Tags, "repeat")
		}
	}
	return p
}

// Send publishes one message (S15-NTFY-2, S15-NTFY-3).
func (n *Notifier) Send(ctx context.Context, raw json.RawMessage, m notify.Message) error {
	c, err := Parse(raw)
	if err != nil {
		return errors.New("ntfy: the channel settings cannot be read")
	}
	body, err := json.Marshal(NewPublish(c.Topic, m))
	if err != nil {
		return errors.New("ntfy: could not encode the message")
	}
	client, err := notify.HTTPClient(ctx, n.clients)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("ntfy: could not create the request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Watchet")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return notify.Unreachable("ntfy", err)
	}
	defer resp.Body.Close()
	return notify.Answer(resp, "ntfy", n.clock.Now())
}
