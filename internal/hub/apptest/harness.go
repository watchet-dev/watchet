// Package apptest hosts the in-process Stage 0 HTTP test harness.
package apptest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/notify/email"
)

// Hub owns the test's TLS listener, fake clock and temporary database.
type Hub struct {
	t            *testing.T
	dir          string
	clock        *clock.Fake
	server       *httptest.Server
	app          *app.App
	appMu        sync.RWMutex
	logs         logBuffer
	env          map[string]string
	modules      []app.Module
	admin        bool
	agents       bool
	agentRelease string
	telegram     *Telegram
	net          *fakeNet
	registry     *Registry
	smtp         email.Network
}

type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

// fixtureWriter translates fake-clock deadlines for the test server's real socket.
type fixtureWriter struct {
	http.ResponseWriter
	clock *clock.Fake
}

func (w fixtureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w fixtureWriter) SetWriteDeadline(deadline time.Time) error {
	if !deadline.IsZero() {
		deadline = clock.Real().Now().Add(deadline.Sub(w.clock.Now()))
	}
	return http.NewResponseController(w.ResponseWriter).SetWriteDeadline(deadline)
}

func (w fixtureWriter) SetReadDeadline(deadline time.Time) error {
	if !deadline.IsZero() {
		deadline = clock.Real().Now().Add(deadline.Sub(w.clock.Now()))
	}
	return http.NewResponseController(w.ResponseWriter).SetReadDeadline(deadline)
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Option configures the in-process fixture.
type Option func(*Hub)

// WithEnv overrides settings in the fixture's environment.
func WithEnv(kv map[string]string) Option {
	return func(h *Hub) {
		for k, v := range kv {
			h.env[k] = v
		}
	}
}

// WithSMTP sends the hub's emails through n, such as a fake SMTP server and its trusted certificate.
func WithSMTP(n email.Network) Option {
	return func(h *Hub) { h.smtp = n }
}

// WithModules appends test-only modules to the production registry.
func WithModules(m ...app.Module) Option {
	return func(h *Hub) { h.modules = append(h.modules, m...) }
}

// New starts the production services behind a test-owned TLS server.
func New(t *testing.T, opts ...Option) *Hub {
	t.Helper()
	h := &Hub{
		t: t, dir: t.TempDir(), clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), env: map[string]string{},
		registry: newRegistry(),
	}
	h.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.appMu.RLock()
		router := h.app.Router
		h.appMu.RUnlock()
		router.ServeHTTP(fixtureWriter{ResponseWriter: w, clock: h.clock}, r)
	}))
	t.Cleanup(func() {
		h.server.Close()
		h.stop(true)
	})
	h.env["WATCHET_PUBLIC_URL"] = h.URL()
	h.env["WATCHET_DATA_DIR"] = h.dir
	h.env["WATCHET_METRICS_TOKEN"] = fixtureMetricsToken
	h.env["WATCHET_BACKUP_MIN_FREE_GB"] = "1"
	for _, opt := range opts {
		opt(h)
	}
	h.start()
	if h.admin {
		h.createAdmin()
	}
	return h
}

func (h *Hub) start() {
	h.t.Helper()
	config, err := app.LoadConfig(nil, func(k string) (string, bool) {
		v, ok := h.env[k]
		return v, ok
	})
	if err != nil {
		h.t.Fatal(err)
	}
	if err := seedDatabase(config.DataDir); err != nil {
		h.t.Fatal(err)
	}
	config.TestAgentRelease = h.agentRelease
	config.TestLightHashing = true
	config.TestDomainLookup = h.registry
	config.TestSMTP = h.smtp
	if h.net != nil {
		config.NetDial = h.net.dial
	}
	h.app, err = app.StartInProcess(h.t.Context(), config, h.clock, &h.logs, h.modules...)
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *Hub) stop(advanceClock bool) {
	h.t.Helper()
	if h.app == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(h.t.Context()), 5*time.Second)
	defer cancel()
	if advanceClock {
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := clock.Real().NewTicker(20 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C():
					h.clock.Advance(250 * time.Millisecond)
				}
			}
		}()
		defer func() { cancel(); <-done }()
	}
	if err := h.app.StopInProcess(ctx); err != nil {
		h.t.Error(err)
	}
	h.app = nil
}

// Restart restarts the hub against the same data and fake clock.
func (h *Hub) Restart() {
	h.RestartAfter(0)
}

// RestartAfter advances the fake clock while the hub is stopped.
func (h *Hub) RestartAfter(downtime time.Duration) {
	h.t.Helper()
	h.appMu.Lock()
	defer h.appMu.Unlock()
	h.stop(false)
	h.clock.Advance(downtime)
	h.start()
}

// DatabaseHolds reports whether the database file or its log contains text, its freed parts included.
func (h *Hub) DatabaseHolds(text string) bool {
	h.t.Helper()
	for _, name := range []string{"watchet.db", "watchet.db-wal"} {
		data, err := os.ReadFile(filepath.Join(h.dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			h.t.Fatal(err)
		}
		if bytes.Contains(data, []byte(text)) {
			return true
		}
	}
	return false
}

// RestartFromWAL restores the database and WAL at a writer boundary before
// shutting down the old services. The fresh app opens the pre-shutdown image.
func (h *Hub) RestartFromWAL() {
	h.t.Helper()
	h.appMu.Lock()
	defer h.appMu.Unlock()
	path := filepath.Join(h.dir, "watchet.db")
	var main, wal []byte
	ctx := h.t.Context()
	if err := h.app.DB.Write(ctx, func(*db.Tx) error {
		var err error
		main, err = os.ReadFile(path)
		if err != nil {
			return err
		}
		wal, err = os.ReadFile(path + "-wal")
		return err
	}); err != nil {
		h.t.Fatal(err)
	}
	if len(wal) <= 32 {
		h.t.Fatal("crash fixture requires a WAL with committed frames")
	}
	if err := h.app.DB.Close(ctx); err != nil {
		h.t.Fatal(err)
	}
	h.stop(false)
	for file, content := range map[string][]byte{path: main, path + "-wal": wal} {
		if err := os.WriteFile(file, content, 0o600); err != nil {
			h.t.Fatal(err)
		}
	}
	h.start()
}

// URL returns the test server's TLS origin.
func (h *Hub) URL() string { return h.server.URL }

// HTTPClient returns the fixture's TLS client for raw protocol tests.
func (h *Hub) HTTPClient() *http.Client { return h.server.Client() }

// Clock returns the manually advanced clock.
func (h *Hub) Clock() *clock.Fake { return h.clock }

// Logs returns the combined captured startup and request logs.
func (h *Hub) Logs() string { return h.logs.String() }

// Read queries the read-only pool for database assertions.
func (h *Hub) Read(t *testing.T, query string, args ...any) []map[string]any {
	t.Helper()
	rows, err := h.app.DB.Reader().QueryContext(t.Context(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var result []map[string]any
	for rows.Next() {
		values := make([]any, len(names))
		dest := make([]any, len(names))
		for i := range dest {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		row := make(map[string]any, len(names))
		for i, name := range names {
			row[name] = values[i]
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

// Exec writes fixture rows through the hub's writer.
func (h *Hub) Exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if err := h.app.DB.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Client holds a test browser's independent cookie jar.
type Client struct {
	hub      *Hub
	http     *http.Client
	password string
	bearer   string
}

// Anon returns a fresh client without cookies.
func (h *Hub) Anon() *Client {
	j, err := cookiejar.New(nil)
	if err != nil {
		h.t.Fatal(err)
	}
	client := *h.server.Client()
	client.Jar = j
	client.Timeout = 10 * time.Second
	return &Client{hub: h, http: &client}
}

// ReqOption adjusts a test HTTP request.
type ReqOption func(*Client, *http.Request)

// Header sets one HTTP request header.
func Header(key, value string) ReqOption {
	return func(_ *Client, r *http.Request) { r.Header.Set(key, value) }
}

// CrossOrigin makes the request originate outside the hub.
func CrossOrigin() ReqOption {
	return func(_ *Client, r *http.Request) {
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Origin", "https://evil.example")
	}
}

// FromIP supplies the forwarded address through the test's loopback proxy.
func FromIP(ip string) ReqOption { return Header("X-Forwarded-For", ip) }

// Do makes a JSON request with a same-origin header by default.
func (c *Client) Do(method, path string, body any, opts ...ReqOption) *Response {
	return c.do(c.hub.t.Context(), method, path, body, opts...)
}

func (c *Client) do(ctx context.Context, method, path string, body any, opts ...ReqOption) *Response {
	h := c.hub
	h.t.Helper()
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			h.t.Fatal(err)
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, h.URL()+path, payload)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Origin", h.URL())
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, opt := range opts {
		opt(c, req)
	}
	res, err := c.http.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		h.t.Fatal(err)
	}
	return &Response{t: h.t, status: res.StatusCode, header: res.Header, data: data}
}

// Response is the buffered response to a fixture request.
type Response struct {
	t      *testing.T
	status int
	header http.Header
	data   []byte
}

// Status returns the HTTP status.
func (r *Response) Status() int { return r.status }

// Header returns a response header.
func (r *Response) Header(key string) string { return r.header.Get(key) }

// Contains reports whether the response body contains text.
func (r *Response) Contains(value string) bool { return bytes.Contains(r.data, []byte(value)) }

// Body returns a copy of the response body for text format assertions.
func (r *Response) Body() []byte { return bytes.Clone(r.data) }

// Code returns the API error code when the body has one.
func (r *Response) Code() string {
	var envelope struct{ Code string }
	_ = json.Unmarshal(r.data, &envelope)
	return envelope.Code
}

// Decode unmarshals the response body into v.
func (r *Response) Decode(v any) {
	r.t.Helper()
	if err := json.Unmarshal(r.data, v); err != nil {
		r.t.Fatal(err)
	}
}

// RunJob runs a registered job once, synchronously, at the fake clock's time.
func (h *Hub) RunJob(name string) error {
	h.t.Helper()
	h.appMu.RLock()
	defer h.appMu.RUnlock()
	return h.app.Jobs.RunNow(h.t.Context(), name)
}

// AwaitHourlyMetrics prepares a manually triggered hourly job by allowing the
// minute rollup to catch up through the end of the preceding hour.
func (h *Hub) AwaitHourlyMetrics(t *testing.T) {
	t.Helper()
	hour := h.clock.Now().Truncate(time.Hour)
	if delay := hour.Add(2 * time.Minute).Sub(h.clock.Now()); delay > 0 {
		h.clock.Advance(delay)
	}
	want := hour.Add(-time.Minute).Unix()
	// A guard against hangs, not a speed limit.
	timeout := time.Now().Add(30 * time.Second)
	for h.Read(t, `SELECT minute_done FROM metrics_state`)[0]["minute_done"].(int64) < want {
		if time.Now().After(timeout) {
			t.Fatal("metrics rollup did not finish the previous hour")
		}
		time.Sleep(time.Millisecond)
	}
}
