package conn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/agent/spool"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

// welcomed serves agents: every accepted hello gets a welcome, then serve has the session.
func welcomed(t *testing.T, client *Client, serve func(context.Context, *Session)) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		s := &Session{socket: ws, protocol: 1}
		hello, err := read(r.Context(), s)
		if err != nil {
			return
		}
		welcome, err := client.New("welcome", &hello.ID, proto.Welcome{Protocol: 1, Config: json.RawMessage("{}")})
		if err != nil || s.Send(r.Context(), welcome) != nil {
			return
		}
		serve(r.Context(), s)
	}))
	t.Cleanup(server.Close)
	client.Socket = "ws" + strings.TrimPrefix(server.URL, "http")
}

func spooled(t *testing.T, c clock.Clock, dir string) *Client {
	t.Helper()
	queue, err := spool.Open(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	return &Client{Clock: c, Hello: Hello("dev", "demo", "linux", "arm64", 1), Modules: &module.Registry{}, Spool: queue}
}

func report(t *testing.T, client *Client) proto.Envelope {
	t.Helper()
	e, err := client.New("report", nil, map[string]any{"name": "test.report", "data": map[string]int{"n": 1}})
	if err == nil {
		err = client.Spool.Put(e)
	}
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func refuse(ctx context.Context, t *testing.T, client *Client, s *Session, id, code string) {
	t.Helper()
	e, err := client.New("error", &id, proto.Error{Code: code, Message: "refused"})
	if err == nil {
		err = s.Send(ctx, e)
	}
	if err != nil {
		t.Error(err)
	}
}

func TestS1_GW_9_UnstoredFrameIsSentAgainInTheSameSession(t *testing.T) {
	c := clock.NewFake(time.Unix(1_700_000_000, 0))
	client := spooled(t, c, t.TempDir())
	want := report(t, client)
	ids := make(chan string, 8)
	connects := make(chan struct{}, 8)
	refusing := make(chan struct{})
	welcomed(t, client, func(ctx context.Context, s *Session) {
		connects <- struct{}{}
		for {
			e, err := read(ctx, s)
			if err != nil {
				return
			}
			ids <- e.ID
			<-refusing
			refuse(ctx, t, client, s, e.ID, proto.CodeInternal)
		}
	})
	online := make(chan struct{})
	client.Ready = func() { close(online) }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = client.Connect(ctx) }()
	defer func() { cancel(); <-done }()

	receive := func() string {
		t.Helper()
		select {
		case id := <-ids:
			return id
		case <-time.After(30 * time.Second):
			t.Fatal("the frame did not come again")
			return ""
		}
	}
	// waiting returns once only the resend's timer is left. The timeout of the write before it closes the connection when
	// the clock passes it before that write returns.
	waiting := func(delay time.Duration) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); c.WaitersIn(delay) == 0 || c.Waiters() > 1; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no resend waits %s", delay)
			}
		}
	}
	if id := receive(); id != want.ID {
		t.Fatalf("first frame %s, want %s", id, want.ID)
	}
	<-online
	c.Advance(time.Second) // the handshake's own 10 s timers are not due with the resend's
	close(refusing)
	for _, delay := range []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second} {
		waiting(delay)
		c.Advance(delay)
		if id := receive(); id != want.ID {
			t.Fatalf("resent frame %s, want the same id %s", id, want.ID)
		}
	}
	if len(connects) != 1 {
		t.Fatalf("%d connects, want one session", len(connects))
	}
	if n, dropped := client.Spool.Stats(); n != 1 || dropped != 0 {
		t.Fatalf("spool holds %d frames, dropped %d", n, dropped)
	}
}

func TestS1_GW_9_InvalidFrameLeavesTheSpool(t *testing.T) {
	client := spooled(t, clock.Real(), t.TempDir())
	bad, good := report(t, client), report(t, client)
	welcomed(t, client, func(ctx context.Context, s *Session) {
		for range 2 {
			if _, err := read(ctx, s); err != nil {
				return
			}
		}
		refuse(ctx, t, client, s, bad.ID, proto.CodeBadMessage)
		refuse(ctx, t, client, s, "01ARZ3NDEKTSV4RRFFQ69G5FAV", proto.CodeBadMessage)
	})
	_ = client.Connect(t.Context())
	if pending := client.Spool.Pending(); len(pending) != 1 || pending[0].ID != good.ID {
		t.Fatalf("spool after the refusal: %+v", pending)
	}
}

func TestS1_AGT_14_DamagedSpoolFileDoesNotKeepTheAgentOffline(t *testing.T) {
	dir := t.TempDir()
	client := spooled(t, clock.Real(), dir)
	bad, good := report(t, client), report(t, client)
	if err := os.WriteFile(filepath.Join(dir, "spool", bad.ID+".json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	received := make(chan string, 2)
	welcomed(t, client, func(ctx context.Context, s *Session) {
		if e, err := read(ctx, s); err == nil {
			received <- e.ID
		}
	})
	online := false
	client.Ready = func() { online = true }
	_ = client.Connect(t.Context())
	if !online || len(received) != 1 || <-received != good.ID {
		t.Fatalf("online=%v, the good frame did not arrive", online)
	}
}

func TestS1_AGT_6_FailureLog(t *testing.T) {
	var out bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(previous)
	c := clock.NewFake(time.Unix(1_700_000_000, 0))
	f := failureLog{clock: c}
	lines := func(want int, about string) {
		t.Helper()
		if n := strings.Count(out.String(), "\n"); n != want {
			t.Fatalf("%s: %d lines, want %d:\n%s", about, n, want, out.String())
		}
		out.Reset()
	}
	reset := func(port string) error {
		return errors.New("read tcp 192.0.2.7:" + port + "->192.0.2.1:443: connection reset by peer")
	}
	f.failed(0, -1, errors.New("dial tcp 192.0.2.1:443: connect: connection refused"))
	if !strings.Contains(out.String(), "level=WARN") || !strings.Contains(out.String(), "connection refused") {
		t.Fatalf("the reason is not in the log: %s", out.String())
	}
	lines(1, "first failure")
	f.failed(0, -1, errors.New("dial tcp 192.0.2.1:443: connect: connection refused"))
	lines(0, "repeat")
	f.failed(0, -1, reset("51000"))
	lines(1, "another reason")
	f.failed(0, -1, reset("51002"))
	lines(0, "the same reason from another port")
	c.Advance(repeatFailure)
	f.failed(0, -1, reset("51004"))
	lines(1, "still offline after an hour")
	expired := func(now string) error {
		return errors.New("tls: failed to verify certificate: x509: certificate has expired or is not yet valid: current time " +
			now + " is after 2026-01-01T00:00:00Z")
	}
	f.failed(0, -1, expired("2026-01-02T03:04:05Z"))
	lines(1, "an expired certificate")
	f.failed(0, -1, expired("2026-01-02T03:04:35Z"))
	lines(0, "the same certificate half a minute later")
	f.connected()
	lines(1, "reconnect")
	f.failed(30*time.Second, -1, reset("51006"))
	f.connected()
	lines(2, "a new kind of failure and its end")
	f.failed(30*time.Second, -1, reset("51008"))
	f.connected()
	lines(0, "flapping")
	f.failed(time.Hour, -1, reset("51010"))
	lines(1, "failure after a steady session")
	f.failed(30*time.Second, proto.CloseReplaced, errors.New("received close frame"))
	if !strings.Contains(out.String(), "token") {
		t.Fatalf("a takeover is not explained: %s", out.String())
	}
}

func TestS1_AGT_14_NewerStateReplacesTheQueuedOne(t *testing.T) {
	t.Parallel()
	client := spooled(t, clock.NewFake(time.Unix(1_800_000_000, 0)), t.TempDir())
	queue := func(name string) string {
		t.Helper()
		e, err := client.New("report", nil, proto.Report{Name: name, Data: json.RawMessage(`{"sources":[]}`)})
		if err != nil {
			t.Fatal(err)
		}
		if err := client.Durable(t.Context(), e); err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	queue("backup.agent_status")
	other, second := queue("test.report"), queue("test.report")
	queue("backup.agent_status")
	newest := queue("backup.agent_status")
	var got []string
	for _, e := range client.Spool.Pending() {
		got = append(got, e.ID)
	}
	if want := []string{other, second, newest}; !slices.Equal(got, want) {
		t.Fatalf("queued = %v, want %v", got, want)
	}
	if _, dropped := client.Spool.Stats(); dropped != 0 {
		t.Fatalf("%d replaced reports count as lost", dropped)
	}
}
