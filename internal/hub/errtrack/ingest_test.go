package errtrack

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/test/migrated"
)

const (
	testKey   = "00000000000000000000000000000001"
	testKey2  = "00000000000000000000000000000002"
	validPath = "/api/1/envelope/?sentry_key=" + testKey
)

type ingestTest struct {
	db      *db.DB
	clock   *clock.Fake
	router  *httpx.Router
	jobs    *jobs.Runner
	service *Service
}

func ingestFixture(t *testing.T) ingestTest {
	t.Helper()
	return ingestFixtureOptions(t, func(*db.Options) {})
}

func ingestFixtureOptions(t *testing.T, amend func(*db.Options)) ingestTest {
	t.Helper()
	f := ingestTest{clock: clock.NewFake(time.Unix(1000, 0))}
	dir := t.TempDir()
	var err error
	opts := db.Options{Path: filepath.Join(dir, "test.db"), Clock: f.clock}
	amend(&opts)
	f.db = migrated.Open(t, opts)
	keys, err := secrets.Load(dir, strings.Repeat("01", 32), "", "", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterSecrets(keys); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Write(t.Context(), func(tx *db.Tx) error {
		for i, ws := range []string{"home", "separate"} {
			if err := workspaces.Create(t.Context(), tx, ws, ws, ws); err != nil {
				return err
			}
			sealed, err := keys.Seal(projectTable, hashKeyColumn, ws, bytes.Repeat([]byte{byte(i + 1)}, 32))
			if err != nil {
				return err
			}
			if err := insertProject(t.Context(), tx, projectScope{workspace: ws, project: ws}, int64(i+1), ws, "php", []string{testKey, testKey2}[i], sealed, nil); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a := access.New(f.db, nil)
	f.jobs = jobs.NewRunner(f.clock, slog.New(slog.DiscardHandler))
	f.router = httpx.NewRouter(httpx.RouterDeps{Clock: f.clock, AuthenticateMachine: a.AuthenticateMachine})
	f.service = New(f.db, f.clock, keys)
	if err := f.service.RegisterIngest(a, f.jobs, f.router); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f ingestTest) req(method, path string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, body)
	for field, value := range headers {
		r.Header.Set(field, value)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}

func (f ingestTest) exec(t *testing.T, stmt string) {
	t.Helper()
	if err := f.db.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), stmt)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS4_ING_1_S4_ING_2_S4_ING_7_Auth(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	const path = "/api/1/envelope/"
	for _, tc := range []struct {
		name, path, sentryAuth, auth string
		code                         int
	}{
		{"header", path, "sEnTrY sentry_version = 7, sentry_key = \"" + testKey + "\"", "", 200},
		{"authorization", path, "Basic sentry_key=" + testKey2, "Sentry sentry_key=" + testKey, 200},
		{"query", validPath, "", "", 200},
		{"precedence header", path + "?sentry_key=" + testKey2, "Sentry sentry_key=" + testKey, "Sentry sentry_key=" + testKey2, 200},
		{"precedence authorization", validPath, "Sentry sentry_version=7", "Sentry sentry_key=" + testKey2, 403},
		{"precedence wrong header", validPath, "Sentry sentry_key=" + testKey2, "", 403},
		{"missing", path, "", "Bearer " + testKey, 401},
		{"empty", path + "?sentry_key=", "", "", 403},
		{"not hex", path + "?sentry_key=" + strings.Repeat("A", 32), "", "", 403},
		{"wrong", path + "?sentry_key=" + testKey2, "", "", 403},
		{"unknown project", "/api/3/envelope/?sentry_key=" + testKey, "", "", 403},
		{"leading zero", "/api/01/envelope/?sentry_key=" + testKey, "", "", 404},
		{"11 digits", "/api/10000000000/envelope/?sentry_key=" + testKey, "", "", 404},
		{"out of range", "/api/2147483648/envelope/?sentry_key=" + testKey, "", "", 404},
		{"not a digit", "/api/a/envelope/?sentry_key=" + testKey, "", "", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := f.req("POST", tc.path, strings.NewReader("{}"), map[string]string{"X-Sentry-Auth": tc.sentryAuth, "Authorization": tc.auth})
			if out.Code != tc.code {
				t.Fatalf("response %d, want %d", out.Code, tc.code)
			}
			if tc.code == 403 {
				assertInvalidProject(t, out)
			}
		})
	}
	f.exec(t, "UPDATE workspaces SET status='suspended' WHERE id='home'")
	assertInvalidProject(t, f.req("POST", validPath, nil, nil))
	f.exec(t, "UPDATE workspaces SET status='active' WHERE id='home'")
	f.exec(t, "UPDATE error_projects SET deleted_ms=1 WHERE id='home'")
	assertInvalidProject(t, f.req("POST", validPath, nil, nil))
}

func assertInvalidProject(t *testing.T, out *httptest.ResponseRecorder) {
	t.Helper()
	var got struct{ Code, Message string }
	if err := json.Unmarshal(out.Body.Bytes(), &got); err != nil || out.Code != 403 ||
		got.Code != "forbidden" || got.Message != "invalid key or project" {
		t.Fatalf("invalid project response = %d %+v (%v)", out.Code, got, err)
	}
}

func TestS4_ING_3_S4_ING_4_OriginAndPaused(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.exec(t, `UPDATE error_projects SET allowed_origins='["https://example.test","http://local.test"]' WHERE id='home'`)
	for _, tc := range []struct {
		origin string
		want   int
	}{
		{"https://EXAMPLE.test:443", 200},
		{"http://local.test:80", 200},
		{"https://example.test:444", 403},
		{"https://example.test/path", 403},
		{"null", 403},
		{"", 403},
	} {
		if out := f.req("POST", validPath, strings.NewReader("{}"), map[string]string{"Origin": tc.origin}); out.Code != tc.want {
			t.Errorf("Origin %q returned %d, want %d", tc.origin, out.Code, tc.want)
		}
	}
	if got := f.req("POST", validPath, strings.NewReader("{}"), nil).Code; got != 200 {
		t.Errorf("request without Origin returned %d", got)
	}
	f.exec(t, "UPDATE error_projects SET paused=1 WHERE id='home'")
	out := f.req("POST", validPath, nil, map[string]string{"Origin": "null"})
	if out.Code != 429 || out.Header().Get("Retry-After") != "60" {
		t.Fatalf("paused response = %d, %q", out.Code, out.Header().Get("Retry-After"))
	}
}

type holdBody struct {
	started, released chan struct{}
	release           sync.Once
	read              bool
}

func (b *holdBody) Read(p []byte) (int, error) {
	if b.read {
		return 0, io.EOF
	}
	b.read = true
	close(b.started)
	<-b.released
	return copy(p, "{}"), io.EOF
}

func (b *holdBody) Close() error {
	b.release.Do(func() { close(b.released) })
	return nil
}

func waitForSlotWaiters(t *testing.T, f ingestTest, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for f.clock.WaitersIn(2*time.Second) != want {
		if ctx.Err() != nil {
			t.Fatalf("waiting at slot = %d, want %d", f.clock.WaitersIn(2*time.Second), want)
		}
		runtime.Gosched()
	}
}

// stall sends a request whose body delivers head and then waits; it returns once the hub waits for the rest.
func (f ingestTest) stall(t *testing.T, head string) (*holdBody, <-chan *httptest.ResponseRecorder) {
	t.Helper()
	holder := &holdBody{started: make(chan struct{}), released: make(chan struct{})}
	t.Cleanup(func() { _ = holder.Close() })
	result := f.send(io.MultiReader(strings.NewReader(head), holder))
	select {
	case <-holder.started:
	case <-t.Context().Done():
		t.Fatal("the hub did not read the body")
	}
	return holder, result
}

func (f ingestTest) send(body io.Reader) <-chan *httptest.ResponseRecorder {
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- f.req("POST", validPath, body, nil) }()
	return result
}

func wantLimited(t *testing.T, what string, out *httptest.ResponseRecorder) {
	t.Helper()
	if out.Code != 429 || out.Header().Get("Retry-After") != "5" {
		t.Fatalf("%s = %d, retry %q", what, out.Code, out.Header().Get("Retry-After"))
	}
}

func TestS4_ING_5_SlowSendersDoNotBlockTheirProject(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	holders := make([]*holdBody, projectRequests)
	slow := make([]<-chan *httptest.ResponseRecorder, projectRequests)
	for i := range projectRequests {
		if i == projectRequests-1 {
			if out := f.req("POST", validPath, strings.NewReader("{}"), nil); out.Code != 200 {
				t.Fatalf("request beside %d slow senders = %d", i, out.Code)
			}
		}
		holders[i], slow[i] = f.stall(t, "")
	}
	wantLimited(t, "request over the project's places", f.req("POST", validPath, strings.NewReader("{}"), nil))
	if out := f.req("POST", "/api/2/envelope/?sentry_key="+testKey2, strings.NewReader("{}"), nil); out.Code != 200 {
		t.Fatalf("other project = %d", out.Code)
	}
	for i, holder := range holders {
		_ = holder.Close()
		if out := <-slow[i]; out.Code != 200 {
			t.Fatalf("slow request %d = %d", i, out.Code)
		}
	}
	wantIdle(t, f)
}

// wantIdle checks that finished requests gave back their places and memory.
func wantIdle(t *testing.T, f ingestTest) {
	t.Helper()
	f.service.mu.Lock()
	defer f.service.mu.Unlock()
	if n := f.service.bodyBytes.Load(); n != 0 || len(f.service.slots) != 0 {
		t.Fatalf("idle hub holds %d body bytes and %d project slots", n, len(f.service.slots))
	}
}

func TestS4_ING_5_OneRequestOfAProjectAtATime(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	holder, slow := f.stall(t, "")
	f.service.mu.Lock()
	busy := f.service.slots[projectScope{"home", "home"}].busy
	f.service.mu.Unlock()
	busy <- struct{}{}
	waiting := f.send(strings.NewReader("{}"))
	waitForSlotWaiters(t, f, 1)
	if out := f.req("POST", "/api/2/envelope/?sentry_key="+testKey2, strings.NewReader("{}"), nil); out.Code != 200 {
		t.Fatalf("other project = %d", out.Code)
	}
	<-busy
	if out := <-waiting; out.Code != 200 {
		t.Fatalf("waiting request = %d", out.Code)
	}
	busy <- struct{}{}
	waiting = f.send(strings.NewReader("{}"))
	waitForSlotWaiters(t, f, 1)
	f.clock.Advance(slotWait)
	wantLimited(t, "request behind two seconds of work", <-waiting)
	<-busy
	_ = holder.Close()
	if out := <-slow; out.Code != 200 {
		t.Fatalf("slow request = %d", out.Code)
	}
	wantIdle(t, f)
}

func TestS4_ING_5_BodyMemory(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	large := "{}\n" + strings.Repeat(" ", smallBody)
	first, firstResult := f.stall(t, large)
	second, secondResult := f.stall(t, large)
	if out := f.req("POST", validPath, strings.NewReader("{}"), nil); out.Code != 200 {
		t.Fatalf("small request beside two large ones = %d", out.Code)
	}
	third := f.send(strings.NewReader(large))
	waitForSlotWaiters(t, f, 1)
	f.clock.Advance(slotWait)
	wantLimited(t, "third large request", <-third)
	_, _ = first.Close(), second.Close()
	for _, result := range []<-chan *httptest.ResponseRecorder{firstResult, secondResult, f.send(strings.NewReader(large))} {
		if out := <-result; out.Code != 200 {
			t.Fatalf("large request = %d", out.Code)
		}
	}
	wantIdle(t, f)
	f.service.bodyBytes.Store(bodyMemory)
	wantLimited(t, "request over the hub's memory for bodies", f.req("POST", validPath, strings.NewReader("{}"), nil))
	f.service.bodyBytes.Add(-bodyMemory)
	wantIdle(t, f)
	if err := f.service.flushDrops(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f, "SELECT dropped_rate FROM error_projects WHERE id='home'"); n != 2 {
		t.Fatalf("%d refusals counted, want 2", n)
	}
}

func TestS4_ING_5_SlowBodiesHoldNoHubWideSlot(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	paths := []string{validPath}
	if err := f.db.Write(t.Context(), func(tx *db.Tx) error {
		for i := int64(3); i <= 6; i++ {
			id := fmt.Sprintf("p%d", i)
			sealed, err := f.service.keys.Seal(projectTable, hashKeyColumn, id, bytes.Repeat([]byte{byte(i)}, 32))
			if err != nil {
				return err
			}
			key := fmt.Sprintf("%032x", i)
			if err := insertProject(t.Context(), tx, projectScope{workspace: "home", project: id}, i, id, "php", key, sealed, nil); err != nil {
				return err
			}
			paths = append(paths, fmt.Sprintf("/api/%d/envelope/?sentry_key=%s", i, key))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var holders []*holdBody
	var held []<-chan *httptest.ResponseRecorder
	t.Cleanup(func() {
		for _, holder := range holders {
			_ = holder.Close()
		}
	})
	run := func(path string, body io.Reader) <-chan *httptest.ResponseRecorder {
		result := make(chan *httptest.ResponseRecorder, 1)
		go func() { result <- f.req("POST", path, body, nil) }()
		return result
	}
	for _, path := range paths[:4] {
		holder := &holdBody{started: make(chan struct{}), released: make(chan struct{})}
		holders = append(holders, holder)
		held = append(held, run(path, holder))
		<-holder.started
	}
	last := run(paths[4], strings.NewReader("{}"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out *httptest.ResponseRecorder
	for out == nil {
		select {
		case out = <-last:
		default:
			if f.clock.WaitersIn(slotWait) > 0 {
				f.clock.Advance(slotWait)
				t.Fatalf("fifth project waited for a hub-wide slot held by slow bodies: %d", (<-last).Code)
			}
			if ctx.Err() != nil {
				t.Fatal("fifth request did not finish")
			}
			runtime.Gosched()
		}
	}
	if out.Code != 200 {
		t.Fatalf("fifth project with four slow bodies in flight = %d", out.Code)
	}
	for i, holder := range holders {
		_ = holder.Close()
		if out := <-held[i]; out.Code != 200 {
			t.Fatalf("slow body %d = %d", i, out.Code)
		}
	}
}

func TestS4_ING_6_S4_STO_6_RateAndDropFlush(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.exec(t, "UPDATE error_projects SET rate_limit_per_min=1 WHERE id='home'")
	call := func() *httptest.ResponseRecorder {
		return f.req("POST", validPath, strings.NewReader("{}\n"+item("event", "{}", false)), nil)
	}
	for range 2 {
		if call().Code != 200 {
			t.Fatal("initial burst failed")
		}
	}
	f.clock.Advance(500 * time.Millisecond)
	if got := call(); got.Code != 429 || got.Header().Get("Retry-After") != "60" {
		t.Fatalf("refill wait = %d %q", got.Code, got.Header().Get("Retry-After"))
	}
	read := func() int64 {
		p, err := readProject(t.Context(), f.db.Reader(), projectScope{"home", "home"})
		if err != nil {
			t.Fatal(err)
		}
		return p.droppedRate
	}
	if read() != 0 {
		t.Fatal("refusal wrote immediately")
	}
	status := f.jobs.Status()
	if len(status) != 1 || status[0].Name != "errors_drop_flush" || status[0].Schedule != "1m0s" {
		t.Fatalf("unexpected schedule: %+v", status)
	}
	f.jobs.Start(t.Context())
	t.Cleanup(func() {
		if err := f.jobs.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	f.clock.Advance(time.Minute)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for f.jobs.Status()[0].LastSuccess.IsZero() {
		if ctx.Err() != nil {
			t.Fatal("scheduled flush did not finish")
		}
		runtime.Gosched()
	}
	if read() != 1 {
		t.Fatal("flush did not persist refusal")
	}
	if err := f.jobs.RunNow(t.Context(), "errors_drop_flush"); err != nil {
		t.Fatal(err)
	}
	if read() != 1 {
		t.Fatal("flush was not idempotent")
	}
	if call().Code != 200 {
		t.Fatal("refill did not restore the token")
	}
	f.exec(t, "UPDATE error_projects SET rate_limit_per_min=2 WHERE id='home'")
	for range 4 {
		if call().Code != 200 {
			t.Fatal("changed rate did not restore a full burst")
		}
	}
}

func TestS4_ING_6_GlobalRate(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.exec(t, "UPDATE error_projects SET rate_limit_per_min=600 WHERE id='home'")
	for i := range 600 {
		if got := sendEvent(f, 1, i+1, "").Code; got != 200 {
			t.Fatalf("global burst rejected a request (%d)", got)
		}
	}
	other := "/api/2/envelope/?sentry_key=" + testKey2
	if got := f.req("POST", other, strings.NewReader("{}"), nil); got.Code != 429 || got.Header().Get("Retry-After") != "1" {
		t.Fatalf("global rate = %d, retry %q", got.Code, got.Header().Get("Retry-After"))
	}
	f.clock.Advance(100 * time.Millisecond)
	if got := f.req("POST", other, strings.NewReader("{}"), nil).Code; got != 200 {
		t.Fatalf("global refill rejected a request (%d)", got)
	}
}

func TestS4_ING_6_SessionsDoNotCostErrors(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.exec(t, "UPDATE error_projects SET rate_limit_per_min=2 WHERE id='home'")
	session := "{}\n" + item("session", "{}", false)
	for range 39 {
		if got := f.req("POST", validPath, strings.NewReader(session), nil).Code; got != 200 {
			t.Fatalf("session envelope = %d", got)
		}
	}
	if got := sendEvent(f, 1, 1, "").Code; got != 200 {
		t.Fatalf("event after a burst of sessions = %d", got)
	}
	if got := f.req("POST", validPath, strings.NewReader(session), nil); got.Code != 429 {
		t.Fatalf("request over the project's request allowance = %d", got.Code)
	}
}

func TestS4_ING_9_LargeRequestsWithoutEventsCostTokens(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.exec(t, "UPDATE error_projects SET rate_limit_per_min=2 WHERE id='home'")
	event := func(n int) string { return item("event", fmt.Sprintf(`{"event_id":"%032x"}`, n), false) }
	filler := item("transaction", strings.Repeat("x", freeDecoded), true)
	send := func(body string) *httptest.ResponseRecorder {
		return f.req("POST", validPath, strings.NewReader(body), nil)
	}
	// The event's token pays for the rest of its envelope, so three of the four tokens are left.
	if out := send("{}\n" + event(1) + filler + filler); out.Code != 200 {
		t.Fatalf("event with large items = %d", out.Code)
	}
	for i := range 3 {
		if out := send("{}\n" + filler); out.Code != 200 {
			t.Fatalf("large request %d without an event = %d", i, out.Code)
		}
	}
	f.service.mu.Lock()
	allowed, _ := f.service.buckets[projectScope{"home", "home"}].events.Check("")
	f.service.mu.Unlock()
	if allowed {
		t.Fatal("large requests without an event cost no tokens")
	}
	if out := send("{}\n" + event(2)); out.Code != 429 || stored(t, f, 2) || !stored(t, f, 1) {
		t.Fatalf("event after the tokens are gone = %d", out.Code)
	}
	// The token for the work before the first event pays for that event too.
	f.clock.Advance(30 * time.Second)
	if out := send("{}\n" + filler + event(3) + event(4)); out.Code != 200 || !stored(t, f, 3) || stored(t, f, 4) {
		t.Fatalf("two events after a large item on the last token = %d, stored %v and %v", out.Code, stored(t, f, 3), stored(t, f, 4))
	}
}

func TestS4_ING_9_ChargeWithoutATokenStopsTheRequest(t *testing.T) {
	t.Parallel()
	source := strings.NewReader(strings.Repeat("x", 4*freeDecoded))
	body := &chargedBody{body: source, take: func() (bool, time.Duration) { return false, 7 * time.Second }}
	n, err := io.Copy(io.Discard, body)
	if n > freeDecoded || body.err == nil || !errors.Is(err, body.err) || body.err.RetryAfter != 7*time.Second {
		t.Fatalf("read %d bytes, %v", n, err)
	}
	if rest := source.Len(); rest < 2*freeDecoded {
		t.Fatalf("only %d bytes left unread", rest)
	}
	if n, err := io.Copy(io.Discard, body); n != 0 || err == nil {
		t.Fatalf("a stopped body gave %d more bytes, %v", n, err)
	}
}

func TestS4_ING_8_S4_API_1_Transport(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	var gzipBody, deflateBody, oversized bytes.Buffer
	for _, tc := range []struct {
		writer io.WriteCloser
		body   string
	}{
		{gzip.NewWriter(&gzipBody), "{}"},
		{zlib.NewWriter(&deflateBody), "{}"},
		{gzip.NewWriter(&oversized), strings.Repeat("a", 5<<20+1)},
	} {
		if _, err := io.WriteString(tc.writer, tc.body); err != nil {
			t.Fatal(err)
		}
		if err := tc.writer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		enc     string
		payload []byte
		code    int
	}{
		{"", []byte("{}"), 200},
		{"identity", []byte("{}"), 200},
		{"gzip", gzipBody.Bytes(), 200},
		{"deflate", deflateBody.Bytes(), 200},
		{"br", []byte("{}"), 415},
		{"gzip, identity", gzipBody.Bytes(), 415},
		{"gzip", oversized.Bytes(), 413},
		{"gzip", []byte("bad gzip"), 400},
	} {
		out := f.req("POST", validPath, bytes.NewReader(tc.payload), map[string]string{"Content-Encoding": tc.enc})
		if out.Code != tc.code {
			t.Errorf("%q/%d bytes returned %d, want %d", tc.enc, len(tc.payload), out.Code, tc.code)
		}
	}
	var n int
	if err := f.db.Reader().QueryRowContext(t.Context(), "SELECT count(*) FROM error_events").Scan(&n); err != nil || n != 0 {
		t.Fatalf("ingest failure wrote events: %d, %v", n, err)
	}
	if err := f.service.flushDrops(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Two refused encodings and the corrupt body; the oversized one has its own counter.
	if invalid, size := scalar(t, f, "SELECT dropped_invalid FROM error_projects WHERE id='home'"),
		scalar(t, f, "SELECT dropped_size FROM error_projects WHERE id='home'"); invalid != 3 || size != 1 {
		t.Fatalf("counted %d invalid and %d oversized requests, want 3 and 1", invalid, size)
	}
	for _, path := range []string{"/api/1/envelope", "/api/1/envelope/", "/api/1/store", "/api/1/store/", "/api/1/security", "/api/1/security/"} {
		if resp := f.req("OPTIONS", path, nil, nil); resp.Code != 204 {
			t.Errorf("preflight %s: %d", path, resp.Code)
		}
		if resp := f.req("POST", path+"?sentry_key="+testKey, strings.NewReader("{}"), nil); resp.Code != 200 {
			t.Errorf("POST %s: %d", path, resp.Code)
		}
	}
	out := f.req("POST", "/api/1/envelope", strings.NewReader(strings.Repeat("a", 1<<20+1)), nil)
	if out.Code != 413 {
		t.Fatalf("compressed size did not precede auth: %d", out.Code)
	}
}
