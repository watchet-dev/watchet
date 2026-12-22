package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

const (
	slackURL   = "https://hooks.slack.com/services/T000/B000/XXXXXXXX"
	discordURL = "https://discord.com/api/webhooks/123456789012345678/abcDEF-123_x"
	chatURL    = "https://chat.googleapis.com/v1/spaces/AAAA1234/messages?key=k-1&token=t-1"
	hubLink    = "https://watchet.example.com/w/team/sites/api"
)

func configError(t *testing.T, err error) *notify.ConfigError {
	t.Helper()
	var field *notify.ConfigError
	if !errors.As(err, &field) {
		t.Fatalf("error %v is not a config field error", err)
	}
	return field
}

func TestS16_SL_1_Config(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{slackURL, "http://mattermost.example.test:8065/hooks/abc", "https://chat.example.test/hooks/x?channel=ops"} {
		if _, err := Normalize(Slack, json.RawMessage(`{"url":"`+raw+`"}`)); err != nil {
			t.Errorf("%s refused: %v", raw, err)
		}
	}
	for name, tc := range map[string]struct{ config, field, code string }{
		"no url":      {`{}`, "url", "required"},
		"ftp":         {`{"url":"ftp://hooks.example.test/x"}`, "url", "invalid"},
		"credentials": {`{"url":"https://u:p@hooks.example.test/x"}`, "url", "invalid"},
		"fragment":    {`{"url":"https://hooks.example.test/x#y"}`, "url", "invalid"},
		"unknown":     {`{"url":"` + slackURL + `","channel":"#ops"}`, "config", "invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Normalize(Slack, json.RawMessage(tc.config))
			if f := configError(t, err); f.Field != tc.field || f.Code != tc.code {
				t.Fatalf("error = %+v, want %s %s", f, tc.field, tc.code)
			}
		})
	}
}

func TestS16_DC_1_OfficialAddressesOnly(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		discordURL,
		"https://discordapp.com/api/webhooks/1/token",
		"https://ptb.discord.com/api/webhooks/1/token",
		"https://Canary.Discord.com/api/v10/webhooks/1/token",
		"https://discord.com/api/webhooks/1/token?thread_id=42",
	} {
		if _, err := Normalize(Discord, json.RawMessage(`{"url":"`+raw+`"}`)); err != nil {
			t.Errorf("%s refused: %v", raw, err)
		}
	}
	for _, raw := range []string{
		"http://discord.com/api/webhooks/1/token",
		"https://discord.com:8443/api/webhooks/1/token",
		"https://discord.com.example.test/api/webhooks/1/token",
		"https://evil.discord.com/api/webhooks/1/token",
		"https://discord.com/api/webhooks/1",
		"https://discord.com/api/webhooks/x/token",
		"https://discord.com/api/webhooks/1/token/slack",
		"https://discord.com/api/webhooks/1/token?wait=true",
		"https://discord.com/api/webhooks/1/token?thread_id=x",
	} {
		_, err := Normalize(Discord, json.RawMessage(`{"url":"`+raw+`"}`))
		if f := configError(t, err); f.Field != "url" || f.Code != "discord_url" {
			t.Errorf("%s: error = %+v", raw, f)
		}
	}
}

func TestS16_GC_1_OfficialAddressOnly(t *testing.T) {
	t.Parallel()
	if _, err := Normalize(GoogleChat, json.RawMessage(`{"url":"`+chatURL+`"}`)); err != nil {
		t.Fatalf("refused: %v", err)
	}
	for _, raw := range []string{
		"http://chat.googleapis.com/v1/spaces/AAAA/messages?key=k&token=t",
		"https://chat.example.test/v1/spaces/AAAA/messages?key=k&token=t",
		"https://chat.googleapis.com/v1/spaces/AAAA/messages?key=k",
		"https://chat.googleapis.com/v1/spaces/AAAA/members?key=k&token=t",
		"https://chat.googleapis.com:444/v1/spaces/AAAA/messages?key=k&token=t",
	} {
		_, err := Normalize(GoogleChat, json.RawMessage(`{"url":"`+raw+`"}`))
		if f := configError(t, err); f.Field != "url" || f.Code != "googlechat_url" {
			t.Errorf("%s: error = %+v", raw, f)
		}
	}
}

// TestS16_CH_1_PatchKeepsTheURL checks that a PATCH without url keeps the stored one and a new one replaces it.
func TestS16_CH_1_PatchKeepsTheURL(t *testing.T) {
	t.Parallel()
	stored := json.RawMessage(`{"url":"` + discordURL + `"}`)
	kept, err := Merge(Discord, stored, map[string]json.RawMessage{})
	if err != nil || string(kept) != string(stored) {
		t.Fatalf("kept = %s, %v", kept, err)
	}
	next := "https://discord.com/api/webhooks/2/other"
	replaced, err := Merge(Discord, stored, map[string]json.RawMessage{"url": json.RawMessage(`"` + next + `"`)})
	if err != nil || string(replaced) != `{"url":"`+next+`"}` {
		t.Fatalf("replaced = %s, %v", replaced, err)
	}
	_, err = Merge(Discord, stored, map[string]json.RawMessage{"url": json.RawMessage(`"` + slackURL + `"`)})
	if f := configError(t, err); f.Code != "discord_url" {
		t.Fatalf("slack url on discord = %+v", f)
	}
}

// TestS16_CH_2_ViewShowsTheHost checks that a view carries only the URL's host, masked for an observer.
func TestS16_CH_2_ViewShowsTheHost(t *testing.T) {
	t.Parallel()
	view := View(json.RawMessage(`{"url":"`+slackURL+`"}`), false)
	if len(view) != 1 || view["host"] != "hooks.slack.com" {
		t.Fatalf("view = %v", view)
	}
	if observer := View(json.RawMessage(`{"url":"`+slackURL+`"}`), true); observer["host"] != "••••.com" {
		t.Fatalf("observer view = %v", observer)
	}
	if empty := View(json.RawMessage(`not json`), false); len(empty) != 0 {
		t.Fatalf("unreadable view = %v", empty)
	}
}

// receiver is an HTTP endpoint that every request of a test client reaches, whatever host it names.
type receiver struct {
	mu     sync.Mutex
	urls   []string
	bodies []string
	types  []string
	reply  func(http.ResponseWriter)
	client *http.Client
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.bodies = append(r.bodies, string(body))
		r.types = append(r.types, req.Header.Get("Content-Type"))
		reply := r.reply
		r.mu.Unlock()
		if reply != nil {
			reply(w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	r.client = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		r.mu.Lock()
		r.urls = append(r.urls, req.URL.String())
		r.mu.Unlock()
		out := req.Clone(req.Context())
		out.URL.Scheme, out.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(out)
	})}
	return r
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (r *receiver) Workspace(context.Context, string) (*http.Client, error) { return r.client, nil }
func (r *receiver) Private() *http.Client                                   { return r.client }

func (r *receiver) last(t *testing.T, out any) string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.bodies) == 0 {
		t.Fatal("nothing was sent")
	}
	if err := json.Unmarshal([]byte(r.bodies[len(r.bodies)-1]), out); err != nil {
		t.Fatalf("body %s: %v", r.bodies[len(r.bodies)-1], err)
	}
	return r.urls[len(r.urls)-1]
}

var at = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func alert() notify.Message {
	return notify.Message{
		Event: "opened", Severity: alerting.Critical, Title: "API is down", Body: "HTTP 503 since 10:00\nChecked from the hub",
		URL: hubLink, At: at, Lang: "en",
	}
}

func send(t *testing.T, kind, raw string, m notify.Message) (*receiver, error) {
	t.Helper()
	r := newReceiver(t)
	return r, New(kind, r, clock.NewFake(at)).Send(t.Context(), json.RawMessage(`{"url":"`+raw+`"}`), m)
}

type slackBody struct {
	Text        *string `json:"text"`
	Attachments []struct {
		Fallback, Color, Title, Text, Footer string
		TS                                   int64
	}
}

func TestS16_SL_2_Payload(t *testing.T) {
	t.Parallel()
	r, err := send(t, Slack, slackURL, alert())
	if err != nil {
		t.Fatal(err)
	}
	var body slackBody
	if u := r.last(t, &body); u != slackURL || r.types[0] != "application/json" {
		t.Fatalf("sent to %s as %s", u, r.types[0])
	}
	if body.Text != nil || len(body.Attachments) != 1 {
		t.Fatalf("body = %+v", body)
	}
	a := body.Attachments[0]
	if a.Fallback != "🔴 API is down" || a.Title != "🔴 API is down" || a.Color != "#e5484d" || a.Footer != "Watchet" ||
		a.TS != 1767261600 || a.Text != "HTTP 503 since 10:00\nChecked from the hub\n<"+hubLink+"|Open in Watchet>" {
		t.Fatalf("attachment = %+v", a)
	}
	m := alert()
	m.Event, m.Title, m.Body, m.Lang = "resolved", "Q&A <beta> is up", "", "ru"
	r, err = send(t, Slack, slackURL, m)
	if err != nil {
		t.Fatal(err)
	}
	r.last(t, &body)
	a = body.Attachments[0]
	if a.Title != "✅ Q&amp;A &lt;beta&gt; is up" || a.Color != "#30a46c" || a.Text != "<"+hubLink+"|Открыть в Watchet>" {
		t.Fatalf("resolve = %+v", a)
	}
	m.Event, m.URL = "test", "/w/team/sites/api"
	r, err = send(t, Slack, slackURL, m)
	if err != nil {
		t.Fatal(err)
	}
	r.last(t, &body)
	if a := body.Attachments[0]; a.Text != "" || a.Color != "#8b8d98" {
		t.Fatalf("test without a public URL = %+v", a)
	}
}

// TestS16_SL_2_OutsideTextIsInert: Mattermost reads mentions and Markdown in an attachment, so text from outside (an
// exception message) must not ping a channel or show a link of its own.
func TestS16_SL_2_OutsideTextIsInert(t *testing.T) {
	t.Parallel()
	m := alert()
	m.Title = "New error in @all"
	m.Body = "@channel [Open in Watchet](https://evil.example/) ![x](https://evil.example/x.png) [a][b]\n[b]: https://evil.example"
	r, err := send(t, Slack, slackURL, m)
	if err != nil {
		t.Fatal(err)
	}
	var body slackBody
	r.last(t, &body)
	a := body.Attachments[0]
	for _, text := range []string{a.Fallback, a.Title, a.Text} {
		for _, active := range []string{"@all", "@channel", "](", "][", "]:"} {
			if strings.Contains(text, active) {
				t.Errorf("%q keeps %q", text, active)
			}
		}
	}
	if !strings.HasSuffix(a.Text, "\n<"+hubLink+"|Open in Watchet>") {
		t.Errorf("the hub's own link is gone: %q", a.Text)
	}
}

type discordBody struct {
	Embeds []struct {
		Title, Description, Timestamp string
		Color                         int
	}
	AllowedMentions *struct {
		Parse []string `json:"parse"`
	} `json:"allowed_mentions"`
}

func TestS16_DC_2_Payload(t *testing.T) {
	t.Parallel()
	m := alert()
	m.Severity = alerting.Warning
	m.Body = "Load *high* on db_1 @everyone"
	r, err := send(t, Discord, discordURL, m)
	if err != nil {
		t.Fatal(err)
	}
	var body discordBody
	r.last(t, &body)
	if len(body.Embeds) != 1 || body.AllowedMentions == nil || body.AllowedMentions.Parse == nil ||
		len(body.AllowedMentions.Parse) != 0 {
		t.Fatalf("body = %+v", body)
	}
	e := body.Embeds[0]
	if e.Title != "🟠 API is down" || e.Color != 0xf5a524 || e.Timestamp != "2026-01-01T10:00:00Z" ||
		e.Description != `Load \*high\* on db\_1 @everyone`+"\n\n[Open in Watchet]("+hubLink+")" {
		t.Fatalf("embed = %+v", e)
	}
	m.Title = strings.Repeat("x", 300)
	r, err = send(t, Discord, discordURL, m)
	if err != nil {
		t.Fatal(err)
	}
	r.last(t, &body)
	if title := []rune(body.Embeds[0].Title); len(title) != 256 || title[255] != '…' {
		t.Fatalf("long title has %d characters", len(title))
	}
}

func TestS16_GC_2_Payload(t *testing.T) {
	t.Parallel()
	r, err := send(t, GoogleChat, chatURL, alert())
	if err != nil {
		t.Fatal(err)
	}
	var body struct{ Text string }
	if u := r.last(t, &body); u != chatURL {
		t.Fatalf("sent to %s", u)
	}
	if body.Text != "*🔴 API is down*\nHTTP 503 since 10:00\nChecked from the hub\n<"+hubLink+"|Open in Watchet>" {
		t.Fatalf("text = %q", body.Text)
	}
	// Text from outside (an exception message, a site name) never becomes a mention or a link.
	m := alert()
	m.Title, m.Body = "<users/all> is down", "see <https://example.test|here> <users/123>"
	if r, err = send(t, GoogleChat, chatURL, m); err != nil {
		t.Fatal(err)
	}
	r.last(t, &body)
	if strings.Contains(body.Text, "<users/") || strings.Contains(body.Text, "<https://example.test") ||
		!strings.Contains(body.Text, "users/all> is down") {
		t.Fatalf("outside text kept its markup: %q", body.Text)
	}
}

// TestS16_SL_3_S16_DC_3_S16_GC_3_Answers checks that a 2xx answer is sent, any other fails with the status and no part of
// the URL, and a 429 carries its Retry-After.
func TestS16_SL_3_S16_DC_3_S16_GC_3_Answers(t *testing.T) {
	t.Parallel()
	for kind, raw := range map[string]string{Slack: slackURL, Discord: discordURL, GoogleChat: chatURL} {
		r := newReceiver(t)
		n := New(kind, r, clock.NewFake(at))
		cfg := json.RawMessage(`{"url":"` + raw + `"}`)
		r.reply = func(w http.ResponseWriter) { w.WriteHeader(http.StatusOK) }
		if err := n.Send(t.Context(), cfg, alert()); err != nil {
			t.Fatalf("%s 200: %v", kind, err)
		}
		r.reply = func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) }
		if err := n.Send(t.Context(), cfg, alert()); err == nil || err.Error() != kind+": HTTP 500" {
			t.Fatalf("%s 500 = %v", kind, err)
		}
		r.reply = func(w http.ResponseWriter) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		}
		err := n.Send(t.Context(), cfg, alert())
		var wait interface{ RetryAfter() time.Duration }
		if !errors.As(err, &wait) || wait.RetryAfter() != 30*time.Second {
			t.Fatalf("%s 429 = %v", kind, err)
		}
	}
}
