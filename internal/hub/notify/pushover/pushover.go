// Package pushover sends Watchet notifications through the Pushover API (Stage 16).
package pushover

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

// endpoint is Pushover's message API.
const endpoint = "https://api.pushover.net/1/messages.json"

// cancelEndpoint cancels the repeats of every emergency message with a tag: <cancelEndpoint><tag>.json (S16-PO-4).
const cancelEndpoint = "https://api.pushover.net/1/receipts/cancel_by_tag/"

// Limits of an emergency's repeat interval and duration (S16-PO-1), and their defaults.
const (
	minRetry      = 30
	maxExpire     = 10800
	defaultRetry  = 60
	defaultExpire = 3600
)

// Pushover's limits of a message, in characters.
const (
	maxTitle   = 250
	maxMessage = 1024
	maxURL     = 512
)

// Config is a Pushover channel's config (S16-PO-1).
type Config struct {
	Token     string `json:"token"`
	User      string `json:"user"`
	Emergency bool   `json:"emergency"`
	RetryS    int    `json:"retry_s"`
	ExpireS   int    `json:"expire_s"`
}

// keyPattern is an application token or a user or group key.
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9]{30}$`)

// Parse decodes and checks a config, filling in the default repeat interval and duration.
func Parse(raw json.RawMessage) (Config, error) {
	var in struct {
		Token     string `json:"token"`
		User      string `json:"user"`
		Emergency bool   `json:"emergency"`
		RetryS    *int   `json:"retry_s"`
		ExpireS   *int   `json:"expire_s"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		return Config{}, notify.Invalid("config", "pushover: expected an object with token, user, emergency, retry_s and expire_s")
	}
	c := Config{Token: in.Token, User: in.User, Emergency: in.Emergency, RetryS: defaultRetry, ExpireS: defaultExpire}
	if in.RetryS != nil {
		c.RetryS = *in.RetryS
	}
	if in.ExpireS != nil {
		c.ExpireS = *in.ExpireS
	}
	switch {
	case c.Token == "":
		return Config{}, &notify.ConfigError{Field: "token", Code: "required", Message: "token is required"}
	case !keyPattern.MatchString(c.Token):
		return Config{}, notify.Invalid("token", "token: expected the 30 letters and digits of an application token")
	case c.User == "":
		return Config{}, &notify.ConfigError{Field: "user", Code: "required", Message: "user is required"}
	case !keyPattern.MatchString(c.User):
		return Config{}, notify.Invalid("user", "user: expected the 30 letters and digits of a user or group key")
	case c.RetryS < minRetry:
		return Config{}, &notify.ConfigError{Field: "retry_s", Code: "out_of_range", Message: "retry_s: at least 30"}
	case c.ExpireS < minRetry || c.ExpireS > maxExpire:
		return Config{}, &notify.ConfigError{Field: "expire_s", Code: "out_of_range", Message: "expire_s: 30 to 10800"}
	case c.RetryS > c.ExpireS:
		return Config{}, &notify.ConfigError{Field: "retry_s", Code: "above_expire", Message: "retry_s: not above expire_s"}
	}
	return c, nil
}

// Normalize checks a client's config and returns it as stored.
func Normalize(raw json.RawMessage) (json.RawMessage, error) {
	c, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(c)
}

// Merge applies a PATCH to the stored config (S16-CH-1): a PATCH without token or user keeps the stored one.
func Merge(stored json.RawMessage, changes map[string]json.RawMessage) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(stored, &fields); err != nil {
		return nil, err
	}
	maps.Copy(fields, changes)
	merged, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return Normalize(merged)
}

// View is the config as an API answer shows it (S16-CH-2): the token and the user key masked.
func View(stored json.RawMessage) map[string]any {
	c, err := Parse(stored)
	if err != nil {
		return map[string]any{}
	}
	return map[string]any{
		"token": secrets.Mask(c.Token), "user": secrets.Mask(c.User), "emergency": c.Emergency,
		"retry_s": c.RetryS, "expire_s": c.ExpireS,
	}
}

// Notifier posts messages to Pushover.
type Notifier struct {
	clients notify.Clients
	clock   clock.Clock
}

// New builds a Pushover notifier on the hub's egress clients.
func New(clients notify.Clients, c clock.Clock) *Notifier {
	return &Notifier{clients: clients, clock: c}
}

// Kind identifies the Pushover channel type.
func (*Notifier) Kind() string { return "pushover" }

// priority maps a message to Pushover's priority (S16-PO-2).
func priority(c Config, m notify.Message) int {
	switch m.Event {
	case "resolved":
		return -1
	case "test", "summary":
		return 0
	}
	if m.Severity != alerting.Critical {
		return 0
	}
	if c.Emergency && (m.Event == "opened" || m.Event == "escalated") {
		return 2
	}
	return 1
}

// cut shortens s to at most limit characters, ending a cut text with an ellipsis.
func cut(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit-1]) + "…"
}

// form is the request of one message (S16-PO-2).
func form(c Config, m notify.Message) url.Values {
	message := m.Body
	if message == "" {
		message = m.Title
	}
	v := url.Values{
		"token": {c.Token}, "user": {c.User}, "title": {cut(m.Title, maxTitle)}, "message": {cut(message, maxMessage)},
		"timestamp": {strconv.FormatInt(m.At.Unix(), 10)},
	}
	if link := notify.Link(m.URL); link != "" && len(link) <= maxURL {
		v.Set("url", link)
		v.Set("url_title", alerttext.OpenLabel(m.Lang))
	}
	p := priority(c, m)
	v.Set("priority", strconv.Itoa(p))
	if p == 2 {
		v.Set("retry", strconv.Itoa(c.RetryS))
		v.Set("expire", strconv.Itoa(c.ExpireS))
		if m.Incident != nil {
			v.Set("tags", m.Incident.ID)
		}
	}
	return v
}

// cancels tells whether a message ends the emergency repeats of its incident: the recovery of a critical incident
// on a channel with the emergency priority on (S16-PO-4).
func cancels(c Config, m notify.Message) bool {
	return c.Emergency && m.Event == "resolved" && m.Severity == alerting.Critical && m.Incident != nil
}

// RateExempt keeps a recovery that cancels emergency repeats out of the rate limit's summary, so the cancel always
// runs; the recovery itself is silent (priority -1) (S16-PO-4).
func (*Notifier) RateExempt(raw json.RawMessage, m notify.Message) bool {
	c, err := Parse(raw)
	return err == nil && cancels(c, m)
}

// Send posts one message (S16-PO-2, S16-PO-3).
func (n *Notifier) Send(ctx context.Context, raw json.RawMessage, m notify.Message) error {
	c, err := Parse(raw)
	if err != nil {
		return errors.New("pushover: the channel settings cannot be read")
	}
	client, err := notify.HTTPClient(ctx, n.clients)
	if err != nil {
		return err
	}
	if cancels(c, m) {
		// A refused cancel (nothing left to cancel, a key Pushover no longer takes) does not hold back the recovery;
		// any other failure fails it, so its retry cancels again.
		target := cancelEndpoint + url.PathEscape(m.Incident.ID) + ".json"
		var refusal *refused
		if err := post(ctx, client, target, url.Values{"token": {c.Token}}); err != nil &&
			(!errors.As(err, &refusal) || !refusal.Permanent()) {
			return err
		}
	}
	return post(ctx, client, endpoint, form(c, m))
}

// post sends one form request to Pushover and reads its answer.
func post(ctx context.Context, client *http.Client, target string, v url.Values) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(v.Encode()))
	if err != nil {
		return errors.New("pushover: could not create the request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Watchet")
	resp, err := client.Do(req)
	if err != nil {
		return notify.Unreachable("pushover", err)
	}
	defer resp.Body.Close()
	return answer(resp)
}

// refused is an answer outside 2xx. Pushover asks clients not to repeat a request it refused with a 4xx answer, the
// monthly limit's 429 included (S16-PO-3).
type refused struct {
	status int
	text   string
}

func (e *refused) Error() string {
	return strings.TrimSpace("pushover: HTTP " + strconv.Itoa(e.status) + " " + e.text)
}

// Permanent marks a 4xx answer: the same request would be refused again.
func (e *refused) Permanent() bool { return e.status >= 400 && e.status < 500 }

// answer reads Pushover's answer: nil for 2xx, else its status and first error text.
func answer(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	out := &refused{status: resp.StatusCode}
	var body struct {
		Errors []string `json:"errors"`
	}
	if out.Permanent() && json.Unmarshal(data, &body) == nil && len(body.Errors) > 0 {
		out.text = cut(strings.Join(strings.Fields(body.Errors[0]), " "), 200)
	}
	return out
}
