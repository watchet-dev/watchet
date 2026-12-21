package pushover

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
	appToken = "azGDORePK8gMaC0QOYAMyEEuzJnyUi"
	userKey  = "uQiRzpo4DXghDmr9QzzfQu27cmVRsG"
	hubLink  = "https://watchet.example.com/w/team/servers/web"
)

func configError(t *testing.T, err error) *notify.ConfigError {
	t.Helper()
	var field *notify.ConfigError
	if !errors.As(err, &field) {
		t.Fatalf("error %v is not a config field error", err)
	}
	return field
}

func TestS16_PO_1_Config(t *testing.T) {
	t.Parallel()
	stored, err := Normalize(json.RawMessage(`{"token":"` + appToken + `","user":"` + userKey + `"}`))
	want := `{"token":"` + appToken + `","user":"` + userKey + `","emergency":false,"retry_s":60,"expire_s":3600}`
	if err != nil || string(stored) != want {
		t.Fatalf("defaults = %s, %v", stored, err)
	}
	stored, err = Normalize(json.RawMessage(`{"token":"` + appToken + `","user":"` + userKey +
		`","emergency":true,"retry_s":30,"expire_s":10800}`))
	if err != nil || !strings.Contains(string(stored), `"emergency":true,"retry_s":30,"expire_s":10800`) {
		t.Fatalf("limits = %s, %v", stored, err)
	}
	base := `"token":"` + appToken + `","user":"` + userKey + `"`
	for name, tc := range map[string]struct{ config, field, code string }{
		"no token":          {`{"user":"` + userKey + `"}`, "token", "required"},
		"short token":       {`{"token":"abc","user":"` + userKey + `"}`, "token", "invalid"},
		"no user":           {`{"token":"` + appToken + `"}`, "user", "required"},
		"bad user":          {`{"token":"` + appToken + `","user":"` + strings.Repeat("-", 30) + `"}`, "user", "invalid"},
		"retry under 30":    {`{` + base + `,"retry_s":29}`, "retry_s", "out_of_range"},
		"expire over 3 h":   {`{` + base + `,"expire_s":10801}`, "expire_s", "out_of_range"},
		"retry over expire": {`{` + base + `,"retry_s":600,"expire_s":300}`, "retry_s", "above_expire"},
		"unknown":           {`{` + base + `,"sound":"siren"}`, "config", "invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Normalize(json.RawMessage(tc.config))
			if f := configError(t, err); f.Field != tc.field || f.Code != tc.code {
				t.Fatalf("error = %+v, want %s %s", f, tc.field, tc.code)
			}
		})
	}
}

// TestS16_CH_1_PatchKeepsTheKeys checks that a PATCH without token or user keeps them, and the view masks both.
func TestS16_CH_1_PatchKeepsTheKeys(t *testing.T) {
	t.Parallel()
	stored, err := Normalize(json.RawMessage(`{"token":"` + appToken + `","user":"` + userKey + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	merged, err := Merge(stored, map[string]json.RawMessage{"emergency": json.RawMessage(`true`), "retry_s": json.RawMessage(`120`)})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(merged)
	if err != nil || c.Token != appToken || c.User != userKey || !c.Emergency || c.RetryS != 120 || c.ExpireS != 3600 {
		t.Fatalf("merged = %+v, %v", c, err)
	}
	view := View(merged)
	if view["token"] != "••••nyUi" || view["user"] != "••••VRsG" || view["emergency"] != true ||
		view["retry_s"] != 120 || view["expire_s"] != 3600 {
		t.Fatalf("view = %v", view)
	}
}

type receiver struct {
	mu     sync.Mutex
	forms  []url.Values
	urls   []string
	reply  func(http.ResponseWriter)
	client *http.Client
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		form, _ := url.ParseQuery(string(body))
		r.mu.Lock()
		r.forms = append(r.forms, form)
		reply := r.reply
		r.mu.Unlock()
		if reply != nil {
			reply(w)
			return
		}
		_, _ = io.WriteString(w, `{"status":1,"request":"abc"}`)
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

func (r *receiver) Workspace(context.Context, string) (*http.Client, error) { return r.client, nil }
func (r *receiver) Private() *http.Client                                   { return r.client }

var at = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func config(emergency bool) json.RawMessage {
	raw, _ := json.Marshal(Config{Token: appToken, User: userKey, Emergency: emergency, RetryS: 120, ExpireS: 1800})
	return raw
}

func TestS16_PO_2_Payload(t *testing.T) {
	t.Parallel()
	r := newReceiver(t)
	n := New(r, clock.NewFake(at))
	critical := notify.Message{
		Event: "opened", Severity: alerting.Critical, Title: "web is offline", Body: "No heartbeat for 3 min", URL: hubLink,
		At: at, Lang: "ru",
	}
	if err := n.Send(t.Context(), config(true), critical); err != nil {
		t.Fatal(err)
	}
	form := r.forms[0]
	if r.urls[0] != "https://api.pushover.net/1/messages.json" || form.Get("token") != appToken ||
		form.Get("user") != userKey || form.Get("title") != "web is offline" ||
		form.Get("message") != "No heartbeat for 3 min" || form.Get("url") != hubLink ||
		form.Get("url_title") != "Открыть в Watchet" || form.Get("timestamp") != "1767261600" ||
		form.Get("priority") != "2" || form.Get("retry") != "120" || form.Get("expire") != "1800" {
		t.Fatalf("emergency form = %v (to %s)", form, r.urls[0])
	}
	for _, tc := range []struct {
		emergency       bool
		event           string
		severity        alerting.Severity
		priority, retry string
	}{
		{false, "opened", alerting.Critical, "1", ""},
		{true, "escalated", alerting.Critical, "2", "120"},
		{true, "reminder", alerting.Critical, "1", ""},
		{true, "opened", alerting.Warning, "0", ""},
		{true, "opened", alerting.Info, "0", ""},
		{true, "resolved", alerting.Critical, "-1", ""},
		{true, "test", "", "0", ""},
		{true, "summary", "", "0", ""},
	} {
		m := critical
		m.Event, m.Severity = tc.event, tc.severity
		if err := n.Send(t.Context(), config(tc.emergency), m); err != nil {
			t.Fatal(err)
		}
		form := r.forms[len(r.forms)-1]
		if form.Get("priority") != tc.priority || form.Get("retry") != tc.retry {
			t.Errorf("%s %s emergency=%v: priority %s retry %q", tc.event, tc.severity, tc.emergency, form.Get("priority"), form.Get("retry"))
		}
	}
	long := critical
	long.Title, long.Body, long.URL = strings.Repeat("t", 300), strings.Repeat("b", 1100), "/w/team/servers/web"
	if err := n.Send(t.Context(), config(false), long); err != nil {
		t.Fatal(err)
	}
	form = r.forms[len(r.forms)-1]
	if len([]rune(form.Get("title"))) != 250 || form.Get("message") != long.Body[:1023]+"…" || form.Has("url") {
		t.Fatalf("long form: title %d, message %d, url %q", len([]rune(form.Get("title"))), len([]rune(form.Get("message"))), form.Get("url"))
	}
}

func TestS16_PO_3_Answers(t *testing.T) {
	t.Parallel()
	r := newReceiver(t)
	n := New(r, clock.NewFake(at))
	m := notify.Message{Event: "test", Title: "Test notification", At: at}
	for _, tc := range []struct {
		status    int
		body      string
		want      string
		permanent bool
	}{
		{
			400, `{"user":"invalid","errors":["user identifier is not a valid user, group, or subscribed user key"],"status":0}`,
			"pushover: HTTP 400 user identifier is not a valid user, group, or subscribed user key", true,
		},
		{
			429, `{"errors":["application has exceeded its message limit"],"status":0}`,
			"pushover: HTTP 429 application has exceeded its message limit", true,
		},
		{500, `oops`, "pushover: HTTP 500", false},
	} {
		r.reply = func(w http.ResponseWriter) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}
		err := n.Send(t.Context(), config(false), m)
		var permanent interface{ Permanent() bool }
		if err == nil || err.Error() != tc.want || errors.As(err, &permanent) && permanent.Permanent() != tc.permanent ||
			tc.permanent && !errors.As(err, &permanent) {
			t.Errorf("%d = %v", tc.status, err)
		}
	}
}
