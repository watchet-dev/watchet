package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

type fakeClients struct {
	client *http.Client
	mu     sync.Mutex
	used   []string
}

func (f *fakeClients) Workspace(_ context.Context, id string) (*http.Client, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.used = append(f.used, "workspace:"+id)
	return f.client, nil
}

func (f *fakeClients) Private() *http.Client {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.used = append(f.used, "private")
	return f.client
}

func configError(t *testing.T, err error) *notify.ConfigError {
	t.Helper()
	var field *notify.ConfigError
	if !errors.As(err, &field) {
		t.Fatalf("error %v is not a config field error", err)
	}
	return field
}

func TestS15_WH_1_Config(t *testing.T) {
	t.Parallel()
	stored, err := Create(json.RawMessage(`{"url":"https://hooks.example.com/in?token=abc","headers":{"Authorization":"Bearer x"}}`))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(stored)
	if err != nil || c.Method != http.MethodPost || c.Headers["Authorization"] != "Bearer x" {
		t.Fatalf("stored = %+v, %v", c, err)
	}
	for name, tc := range map[string]struct{ config, field, code string }{
		"no url":           {`{}`, "url", "required"},
		"relative":         {`{"url":"/hook"}`, "url", "invalid"},
		"ftp":              {`{"url":"ftp://example.com/x"}`, "url", "invalid"},
		"credentials":      {`{"url":"https://user:pw@example.com/x"}`, "url", "invalid"},
		"fragment":         {`{"url":"https://example.com/x#frag"}`, "url", "invalid"},
		"long":             {`{"url":"https://example.com/` + strings.Repeat("a", 2048) + `"}`, "url", "too_long"},
		"method":           {`{"url":"https://example.com/x","method":"GET"}`, "method", "invalid"},
		"reserved header":  {`{"url":"https://example.com/x","headers":{"Content-Type":"text/plain"}}`, "headers", "not_allowed"},
		"watchet header":   {`{"url":"https://example.com/x","headers":{"X-Watchet-Signature":"x"}}`, "headers", "not_allowed"},
		"bad header name":  {`{"url":"https://example.com/x","headers":{"Bad Name":"x"}}`, "headers", "invalid"},
		"header newline":   {`{"url":"https://example.com/x","headers":{"X-A":"a\nb"}}`, "headers", "invalid"},
		"client secret":    {`{"url":"https://example.com/x","secret":"mine"}`, "secret", "not_allowed"},
		"unknown field":    {`{"url":"https://example.com/x","extra":1}`, "config", "invalid"},
		"too many headers": {`{"url":"https://example.com/x","headers":{` + manyHeaders(11) + `}}`, "headers", "too_many"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Create(json.RawMessage(tc.config))
			if field := configError(t, err); field.Field != tc.field || field.Code != tc.code {
				t.Fatalf("error = %+v, want %s %s", field, tc.field, tc.code)
			}
		})
	}
	if _, err := Create(json.RawMessage(`{"url":"https://example.com/x","method":"PUT","headers":{` + manyHeaders(10) + `}}`)); err != nil {
		t.Fatalf("ten headers and PUT: %v", err)
	}

	// A PATCH keeps a header sent back masked, replaces the others and refuses a secret.
	merged, err := Merge(stored, map[string]json.RawMessage{
		"headers": json.RawMessage(`{"Authorization":"••••","X-Team":"ops"}`),
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := Parse(merged); m.Headers["Authorization"] != "Bearer x" || m.Headers["X-Team"] != "ops" || m.Secret != c.Secret {
		t.Fatalf("merged = %+v", m)
	}
	if _, err := Merge(stored, map[string]json.RawMessage{"headers": json.RawMessage(`{"X-New":"••••"}`)}, false); err == nil {
		t.Fatal("a masked value for a new header was kept")
	}
	if _, err := Merge(stored, map[string]json.RawMessage{"secret": json.RawMessage(`"x"`)}, false); configError(t, err).Code != "not_allowed" {
		t.Fatal("a client secret was accepted")
	}
}

func manyHeaders(n int) string {
	parts := make([]string, n)
	for i := range n {
		parts[i] = `"X-H` + string(rune('a'+i)) + `":"v"`
	}
	return strings.Join(parts, ",")
}

// TestS15_WH_1_NewHostNeedsTheHeaders checks that stored header values go only to the host they were entered for:
// a PATCH that moves the URL to another host must send every header value again in full.
func TestS15_WH_1_NewHostNeedsTheHeaders(t *testing.T) {
	t.Parallel()
	stored, err := Create(json.RawMessage(`{"url":"https://hooks.example.com/a","headers":{"Authorization":"Bearer abc123"}}`))
	if err != nil {
		t.Fatal(err)
	}
	merge := func(changes string) (Config, error) {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(changes), &m); err != nil {
			t.Fatal(err)
		}
		out, err := Merge(stored, m, false)
		if err != nil {
			return Config{}, err
		}
		return Parse(out)
	}
	for _, changes := range []string{
		`{"url":"https://other.example.net/a"}`,
		`{"url":"https://other.example.net/a","headers":{"Authorization":"••••c123"}}`,
		`{"url":"https://hooks.example.com:8443/a"}`,
		`{"url":"http://hooks.example.com/a"}`,
	} {
		_, err := merge(changes)
		if f := configError(t, err); f.Field != "headers" || f.Code != "reenter" {
			t.Fatalf("%s: error = %+v", changes, f)
		}
	}
	for changes, want := range map[string]string{
		`{"url":"https://HOOKS.example.com/b"}`:                                          "Bearer abc123",
		`{"url":"https://other.example.net/a","headers":{"Authorization":"Bearer new"}}`: "Bearer new",
		`{"url":"https://other.example.net/a","headers":{}}`:                             "",
	} {
		c, err := merge(changes)
		if err != nil || c.Headers["Authorization"] != want {
			t.Fatalf("%s: headers = %v, %v", changes, c.Headers, err)
		}
	}
}

func TestS15_WH_2_SecretIsGeneratedAndReplaced(t *testing.T) {
	t.Parallel()
	first, err := Create(json.RawMessage(`{"url":"https://example.com/x"}`))
	if err != nil {
		t.Fatal(err)
	}
	second, err := Create(json.RawMessage(`{"url":"https://example.com/x"}`))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := Parse(first)
	b, _ := Parse(second)
	if len(a.Secret) != 43 || a.Secret == b.Secret {
		t.Fatalf("secrets %q and %q", a.Secret, b.Secret)
	}
	replaced, err := Merge(first, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := Parse(replaced); r.Secret == a.Secret || len(r.Secret) != 43 {
		t.Fatalf("new secret %q", r.Secret)
	}
	if v := View(first, false, false); v["secret"] == a.Secret || !strings.HasPrefix(v["secret"].(string), "••••") {
		t.Fatalf("view shows the secret: %v", v)
	}
	if v := View(first, false, true); v["secret"] != a.Secret {
		t.Fatalf("full view = %v", v)
	}
	if v := View(first, true, true); v["secret"] == a.Secret || v["url"] == a.URL {
		t.Fatalf("observer view = %v", v)
	}
}

type received struct {
	method string
	header http.Header
	body   []byte
}

func receiver(t *testing.T, status func(n int) (int, http.Header)) (*httptest.Server, func() []received) {
	t.Helper()
	var mu sync.Mutex
	var got []received
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, received{method: r.Method, header: r.Header.Clone(), body: body})
		n := len(got)
		mu.Unlock()
		code, header := status(n)
		for k, v := range header {
			w.Header()[k] = v
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []received {
		mu.Lock()
		defer mu.Unlock()
		return append([]received(nil), got...)
	}
}

func TestS15_WH_3_PayloadAndSignature(t *testing.T) {
	t.Parallel()
	srv, got := receiver(t, func(int) (int, http.Header) { return http.StatusNoContent, nil })
	clients := &fakeClients{client: srv.Client()}
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	n := New(clients, clock.NewFake(now))
	stored, err := Create(json.RawMessage(`{"url":"` + srv.URL + `/hook","method":"PUT","headers":{"X-Team":"ops"}}`))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := Parse(stored)
	started := now.Add(-90 * time.Minute)
	resolved := now.Add(-time.Minute)
	m := notify.Message{
		Event: "resolved", Severity: alerting.Critical, Title: "example.com is up again", Body: "Was down 03:36–05:05",
		URL: "https://watchet.example/w/a/incidents/i1", Fields: map[string]string{"delivery_id": "d1"},
		Source:   &alerting.MessageSource{Type: "site", ID: "s1", Name: "example.com"},
		Incident: &alerting.MessageIncident{ID: "i1", Kind: "site_down", StartedAt: started, ResolvedAt: &resolved},
	}
	if err := n.Send(t.Context(), stored, m); err != nil {
		t.Fatal(err)
	}
	requests := got()
	if len(requests) != 1 || requests[0].method != http.MethodPut {
		t.Fatalf("requests = %+v", requests)
	}
	r := requests[0]
	mac := hmac.New(sha256.New, []byte(c.Secret))
	mac.Write(r.body)
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); r.header.Get("X-Watchet-Signature") != want {
		t.Fatalf("signature %q, want %q", r.header.Get("X-Watchet-Signature"), want)
	}
	for name, want := range map[string]string{
		"Content-Type": "application/json", "X-Watchet-Event": "incident.resolved", "X-Watchet-Delivery": "d1",
		"X-Team": "ops",
	} {
		if r.header.Get(name) != want {
			t.Errorf("%s = %q, want %q", name, r.header.Get(name), want)
		}
	}
	want := `{"version":1,"event":"incident.resolved","severity":"critical","title":"example.com is up again",` +
		`"body":"Was down 03:36–05:05","url":"https://watchet.example/w/a/incidents/i1",` +
		`"source":{"type":"site","id":"s1","name":"example.com"},` +
		`"incident":{"id":"i1","kind":"site_down","started_at":"2026-03-04T03:36:07Z","resolved_at":"2026-03-04T05:05:07Z","duration_s":5340},` +
		`"delivery_id":"d1","sent_at":"2026-03-04T05:06:07Z"}`
	if string(r.body) != want {
		t.Fatalf("body\n%s\nwant\n%s", r.body, want)
	}
	if len(clients.used) != 1 || clients.used[0] != "private" {
		t.Fatalf("clients = %v, want the hub's private client", clients.used)
	}

	// A test has no source or incident; an open incident has no resolve time.
	open := NewPayload(notify.Message{
		Event: "opened", Severity: alerting.Warning,
		Incident: &alerting.MessageIncident{ID: "i2", Kind: "cpu_high", StartedAt: started},
	}, now)
	body, _ := json.Marshal(open)
	if !strings.Contains(string(body), `"incident":{"id":"i2","kind":"cpu_high","started_at":"2026-03-04T03:36:07Z","resolved_at":null,"duration_s":null}`) {
		t.Fatalf("open incident = %s", body)
	}
	test, _ := json.Marshal(NewPayload(notify.Message{Event: "test"}, now))
	if !strings.Contains(string(test), `"event":"test","severity":"info"`) || !strings.Contains(string(test), `"source":null,"incident":null`) {
		t.Fatalf("test payload = %s", test)
	}
	if Event("escalated") != "incident.escalated" || Event("summary") != "summary" || Event("point") != "incident.point" {
		t.Fatal("event names")
	}
}

func TestS15_WH_4_Answers(t *testing.T) {
	t.Parallel()
	statuses := []struct {
		code   int
		header http.Header
	}{
		{http.StatusInternalServerError, nil},
		{http.StatusTooManyRequests, http.Header{"Retry-After": {"120"}}},
		{http.StatusFound, http.Header{"Location": {"https://elsewhere.example/"}}},
		{http.StatusServiceUnavailable, http.Header{"Retry-After": {"Wed, 04 Mar 2026 05:08:07 GMT"}}},
	}
	srv, got := receiver(t, func(n int) (int, http.Header) {
		return statuses[n-1].code, statuses[n-1].header
	})
	clients := &fakeClients{client: srv.Client()}
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	n := New(clients, clock.NewFake(now))
	stored, err := Create(json.RawMessage(`{"url":"` + srv.URL + `/hook?token=very-secret-query","headers":{"Authorization":"Bearer header-secret"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct {
		text  string
		after time.Duration
	}{{"webhook: HTTP 500", 0}, {"webhook: HTTP 429", 2 * time.Minute}, {"webhook: HTTP 302", 0}, {"webhook: HTTP 503", 2 * time.Minute}} {
		err := n.Send(t.Context(), stored, notify.Message{Event: "test"})
		var answer *notify.HTTPError
		if !errors.As(err, &answer) || err.Error() != want.text || answer.RetryAfter() != want.after {
			t.Fatalf("answer %d = %v, want %s after %s", i, err, want.text, want.after)
		}
	}
	if len(got()) != len(statuses) {
		t.Fatalf("a redirect was followed: %d requests", len(got()))
	}
	srv.Close()
	err = n.Send(t.Context(), stored, notify.Message{Event: "test"})
	if err == nil || !strings.HasPrefix(err.Error(), "webhook: ") || strings.Contains(err.Error(), "very-secret-query") ||
		strings.Contains(err.Error(), "header-secret") || strings.Contains(err.Error(), "Post") {
		t.Fatalf("transport error = %v", err)
	}
}
