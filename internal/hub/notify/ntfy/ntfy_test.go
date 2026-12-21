package ntfy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

type clients struct{ client *http.Client }

func (c clients) Workspace(context.Context, string) (*http.Client, error) { return c.client, nil }
func (c clients) Private() *http.Client                                   { return c.client }

func TestS15_NTFY_1_Config(t *testing.T) {
	t.Parallel()
	stored, err := Normalize(json.RawMessage(`{"topic":"watchet-alerts"}`))
	if err != nil || string(stored) != `{"url":"https://ntfy.sh","topic":"watchet-alerts"}` {
		t.Fatalf("default server = %s, %v", stored, err)
	}
	stored, err = Normalize(json.RawMessage(`{"url":"https://ntfy.example.com/","topic":"a_b-1","token":"tk_abc"}`))
	if err != nil || string(stored) != `{"url":"https://ntfy.example.com","topic":"a_b-1","token":"tk_abc"}` {
		t.Fatalf("own server = %s, %v", stored, err)
	}
	for name, tc := range map[string]struct{ config, field, code string }{
		"no topic":    {`{}`, "topic", "required"},
		"bad topic":   {`{"topic":"a b"}`, "topic", "invalid"},
		"long topic":  {`{"topic":"` + strings.Repeat("a", 65) + `"}`, "topic", "invalid"},
		"query":       {`{"url":"https://ntfy.example.com/?x=1","topic":"a"}`, "url", "invalid"},
		"credentials": {`{"url":"https://u:p@ntfy.example.com","topic":"a"}`, "url", "invalid"},
		"token space": {`{"topic":"a","token":"a b"}`, "token", "invalid"},
		"unknown":     {`{"topic":"a","priority":5}`, "config", "invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Normalize(json.RawMessage(tc.config))
			var field *notify.ConfigError
			if !errors.As(err, &field) || field.Field != tc.field || field.Code != tc.code {
				t.Fatalf("error = %v, want %s %s", err, tc.field, tc.code)
			}
		})
	}
	view := View(json.RawMessage(`{"url":"https://ntfy.sh","topic":"secret-topic","token":"tk_0123456789abcdef"}`), false)
	if view["topic"] != "secret-topic" || view["token"] != "••••cdef" {
		t.Fatalf("view = %v", view)
	}
	if observer := View(json.RawMessage(`{"url":"https://ntfy.sh","topic":"secret-topic"}`), true); observer["topic"] == "secret-topic" {
		t.Fatalf("observer view = %v", observer)
	}
}

// TestS15_NTFY_1_NewServerNeedsTheToken checks that a stored token goes only to the server it was entered for: a
// PATCH that moves the channel to another server must send the token again or remove it.
func TestS15_NTFY_1_NewServerNeedsTheToken(t *testing.T) {
	t.Parallel()
	stored := json.RawMessage(`{"url":"https://ntfy.sh","topic":"ops","token":"tk_abc123"}`)
	merge := func(changes string) (Config, error) {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(changes), &m); err != nil {
			t.Fatal(err)
		}
		out, err := Merge(stored, m)
		if err != nil {
			return Config{}, err
		}
		return Parse(out)
	}
	for _, changes := range []string{`{"url":"https://ntfy.example.com"}`, `{"url":"http://ntfy.sh"}`} {
		_, err := merge(changes)
		var f *notify.ConfigError
		if !errors.As(err, &f) || f.Field != "token" || f.Code != "reenter" {
			t.Fatalf("%s: error = %v", changes, err)
		}
	}
	for changes, want := range map[string]string{
		`{"topic":"night"}`:                                   "tk_abc123",
		`{"url":"https://ntfy.sh/"}`:                          "tk_abc123",
		`{"url":"https://ntfy.example.com","token":"tk_new"}`: "tk_new",
		`{"url":"https://ntfy.example.com","token":""}`:       "",
	} {
		c, err := merge(changes)
		if err != nil || c.Token != want {
			t.Fatalf("%s: config = %+v, %v", changes, c, err)
		}
	}
	if out, err := Merge(json.RawMessage(`{"url":"https://ntfy.sh","topic":"ops"}`),
		map[string]json.RawMessage{"url": json.RawMessage(`"https://ntfy.example.com"`)}); err != nil ||
		!strings.Contains(string(out), "ntfy.example.com") {
		t.Fatalf("no token: %s, %v", out, err)
	}
}

func TestS15_NTFY_2_Publish(t *testing.T) {
	t.Parallel()
	var got struct {
		auth string
		body []byte
		path string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got.auth, got.path = r.Header.Get("Authorization"), r.URL.Path
		got.body, _ = io.ReadAll(r.Body)
	}))
	defer srv.Close()
	n := New(clients{srv.Client()}, clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
	config := json.RawMessage(`{"url":"` + srv.URL + `","topic":"alerts","token":"tk_abc"}`)
	m := notify.Message{
		Event: "opened", Severity: alerting.Critical, Title: "example.com is down", Body: "Reason: HTTP 502",
		URL: "https://watchet.example/w/a/incidents/1",
	}
	if err := n.Send(t.Context(), config, m); err != nil {
		t.Fatal(err)
	}
	want := `{"topic":"alerts","title":"example.com is down","message":"Reason: HTTP 502","priority":5,` +
		`"tags":["rotating_light"],"click":"https://watchet.example/w/a/incidents/1"}`
	if string(got.body) != want || got.auth != "Bearer tk_abc" || got.path != "/" {
		t.Fatalf("request %s %q %q", got.body, got.auth, got.path)
	}
	for _, tc := range []struct {
		m        notify.Message
		priority int
		tags     string
	}{
		{notify.Message{Event: "opened", Severity: alerting.Warning}, 3, "warning"},
		{notify.Message{Event: "point", Severity: alerting.Info}, 3, "information_source"},
		{notify.Message{Event: "reminder", Severity: alerting.Critical}, 5, "rotating_light,repeat"},
		{notify.Message{Event: "escalated", Severity: alerting.Critical}, 5, "rotating_light"},
		{notify.Message{Event: "resolved", Severity: alerting.Critical}, 2, "white_check_mark"},
		{notify.Message{Event: "test"}, 3, "test_tube"},
		{notify.Message{Event: "summary", Title: "3 more alerts"}, 3, "clipboard"},
	} {
		p := NewPublish("t", tc.m)
		if p.Priority != tc.priority || strings.Join(p.Tags, ",") != tc.tags {
			t.Errorf("%s %s: priority %d tags %v", tc.m.Event, tc.m.Severity, p.Priority, p.Tags)
		}
	}
	if p := NewPublish("t", notify.Message{Event: "summary", Title: "3 more alerts"}); p.Message != "3 more alerts" || p.Click != "" {
		t.Fatalf("empty body = %+v", p)
	}
	if p := NewPublish("t", notify.Message{Event: "opened", Title: "x", URL: "/w/a/sites/1"}); p.Click != "" {
		t.Fatalf("a path became the click action: %+v", p)
	}
}

func TestS15_NTFY_3_Answers(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	n := New(clients{srv.Client()}, clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
	err := n.Send(t.Context(), json.RawMessage(`{"url":"`+srv.URL+`","topic":"alerts"}`), notify.Message{Event: "test"})
	var answer *notify.HTTPError
	if !errors.As(err, &answer) || err.Error() != "ntfy: HTTP 429" || answer.RetryAfter() != 30*time.Second {
		t.Fatalf("answer = %v", err)
	}
}
