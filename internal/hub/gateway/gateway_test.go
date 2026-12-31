package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/proto"
)

const wsPath = "/api/watchet/agent/ws"

type fixture struct {
	a        *app.App
	register func(*gateway.Gateway) error
}

func (*fixture) Name() string { return "gateway_fixture" }
func (f *fixture) Register(a *app.App, _ *httpx.Router) error {
	f.a = a
	if f.register != nil {
		return f.register(a.Gateway)
	}
	return nil
}
func (*fixture) Start(context.Context) error { return nil }
func (*fixture) Stop(context.Context) error  { return nil }

func hub(t *testing.T, register func(*gateway.Gateway) error) (*apptest.Hub, *fixture, servers.Enrolled) {
	t.Helper()
	f := &fixture{register: register}
	h := apptest.New(t, apptest.WithAgents(), apptest.WithModules(f))
	h.Exec(t, "INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('ws','Workspace','ws',1,1)")
	return h, f, enrolled(t, f, "ws")
}

func enrolled(t *testing.T, f *fixture, ws string) servers.Enrolled {
	t.Helper()
	var issue servers.Enrollment
	if err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		var err error
		issue, err = f.a.Servers.Create(tx.Context(), tx, ws, "tester", "Server", nil, nil, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	token, err := f.a.Servers.Enroll(t.Context(), issue.Code, "host")
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func dial(t *testing.T, h *apptest.Hub, token string) *gatewaytest.Agent {
	t.Helper()
	a := h.WireAgent(t, token)
	if err := a.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	return a
}

func send(t *testing.T, a *gatewaytest.Agent, h *apptest.Hub, kind string, re *string, data string) string {
	t.Helper()
	id := db.NewID(h.Clock())
	e := proto.Envelope{V: 1, Type: kind, ID: id, Re: re, TS: h.Clock().Now().Unix(), Data: json.RawMessage(data)}
	if err := a.Send(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	return id
}

func read(t *testing.T, a *gatewaytest.Agent) proto.Envelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	e, err := a.Receive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func closeCode(t *testing.T, a *gatewaytest.Agent, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := a.Receive(ctx)
	if code := websocket.CloseStatus(err); int(code) != want {
		t.Fatalf("close=%d, want %d (%v)", code, want, err)
	}
}

func hello(t *testing.T, a *gatewaytest.Agent, h *apptest.Hub) string {
	t.Helper()
	return send(t, a, h, "hello", nil, `{"agent_version":"1.2.3","protocol":{"min":1,"max":2},"host":{"hostname":"pi","tz":"UTC"},"capabilities":["test"]}`)
}

func live(t *testing.T, h *apptest.Hub, token string) *gatewaytest.Agent {
	t.Helper()
	a := dial(t, h, token)
	id := hello(t, a, h)
	e := read(t, a)
	if e.Type != "welcome" || e.Re == nil || *e.Re != id {
		t.Fatalf("invalid welcome: %+v", e)
	}
	return a
}

func expectError(t *testing.T, a *gatewaytest.Agent, code string) {
	t.Helper()
	e := read(t, a)
	var body proto.Error
	if e.Type != "error" || json.Unmarshal(e.Data, &body) != nil || body.Code != code {
		t.Fatalf("want error %s: %s %s", code, e.Type, e.Data)
	}
}

func eventually(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatal("condition was not reached")
		}
		runtime.Gosched()
	}
}

func TestS1_GW_1_MachineAuthentication(t *testing.T) {
	h, _, token := hub(t, nil)
	for _, credential := range []string{"", "Bearer invalid", "Bearer wta_" + strings.Repeat("A", 43)} {
		r := h.Anon().Do("GET", wsPath, nil, apptest.Header("Authorization", credential))
		if r.Status() != 401 || r.Code() != "unauthenticated" {
			t.Fatalf("auth=%d %s", r.Status(), r.Code())
		}
	}
	r := h.Anon().Do("GET", wsPath, nil, apptest.Header("Authorization", "Bearer "+token.Token))
	if r.Status() < 400 || r.Status() >= 500 || r.Status() == 401 || r.Status() == 403 {
		t.Fatalf("non-upgrade request: %d", r.Status())
	}
}

func TestS1_GW_3_S1_GW_4_S1_GW_5_Handshake(t *testing.T) {
	h, f, token := hub(t, nil)
	t.Run("valid", func(t *testing.T) {
		a := live(t, h, token.Token)
		eventually(t, func() bool { return f.a.Gateway.Connected(token.ServerID) })
		a.Disconnect()
	})
	t.Run("version", func(t *testing.T) {
		a := dial(t, h, token.Token)
		send(t, a, h, "hello", nil, `{"agent_version":"1.2.3","protocol":{"min":2,"max":3}}`)
		expectError(t, a, "unsupported_version")
		closeCode(t, a, proto.CloseUnsupported)
	})
	t.Run("bad hello", func(t *testing.T) {
		a := dial(t, h, token.Token)
		send(t, a, h, "hello", nil, `{}`)
		closeCode(t, a, proto.CloseHello)
	})
	t.Run("timeout", func(t *testing.T) {
		a := dial(t, h, token.Token)
		eventually(t, func() bool { return h.Clock().WaitersIn(10*time.Second) > 0 })
		h.Clock().Advance(10 * time.Second)
		closeCode(t, a, proto.CloseHello)
	})
}

// One token must not hold the hub's memory with connections that never finish their hello.
func TestS1_GW_14_BoundedBeforeHello(t *testing.T) {
	h, f, token := hub(t, nil)
	other := enrolled(t, f, "ws")
	large := json.RawMessage(`{"pad":"` + strings.Repeat("x", 20<<10) + `"}`)

	a := dial(t, h, token.Token)
	send(t, a, h, "hello", nil, string(large))
	closeCode(t, a, int(websocket.StatusMessageTooBig))

	waiting := make([]*gatewaytest.Agent, 0, 4)
	for range 4 {
		// The closed connection above frees its place a moment later.
		var next *gatewaytest.Agent
		eventually(t, func() bool {
			next = h.WireAgent(t, token.Token)
			return next.Connect(t.Context()) == nil
		})
		waiting = append(waiting, next)
	}
	if err := h.WireAgent(t, token.Token).Connect(t.Context()); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("a fifth connection waits for its hello: %v", err)
	}
	live(t, h, other.Token)

	// A connection leaves the count when it closes and when its hello is accepted.
	waiting[0].Disconnect()
	var session *gatewaytest.Agent
	eventually(t, func() bool {
		session = h.WireAgent(t, token.Token)
		return session.Connect(t.Context()) == nil
	})
	hello(t, session, h)
	if e := read(t, session); e.Type != "welcome" {
		t.Fatalf("no welcome: %+v", e)
	}
	dial(t, h, token.Token)

	send(t, session, h, "future", nil, string(large))
	send(t, session, h, "welcome", nil, `{}`)
	expectError(t, session, "bad_message")
}

func TestS1_GW_6_S1_GW_7_ReplaceAndLimits(t *testing.T) {
	h, f, token := hub(t, nil)
	first := live(t, h, token.Token)
	// Read the first connection concurrently so it can reply to the close frame.
	closed := make(chan error, 1)
	go func() { _, err := first.Receive(t.Context()); closed <- err }()
	second := live(t, h, token.Token)
	if code := websocket.CloseStatus(<-closed); code != proto.CloseReplaced {
		t.Fatalf("replacement close = %d", code)
	}
	if rows := h.Read(t, "SELECT connected FROM servers WHERE id=?", token.ServerID); rows[0]["connected"] != int64(1) {
		t.Fatal("replaced session marked successor offline")
	}
	send(t, second, h, "welcome", nil, `{}`)
	expectError(t, second, "bad_message")
	for range 100 {
		e := proto.Envelope{V: 1, Type: "future", ID: db.NewID(h.Clock()), Data: json.RawMessage(`{}`)}
		if err := second.Send(t.Context(), e); err != nil {
			break
		}
	}
	closeCode(t, second, 1008)
	eventually(t, func() bool { return !f.a.Gateway.Connected(token.ServerID) })
}

func TestS1_GW_6_RetryDisconnectCleanup(t *testing.T) {
	h, f, token := hub(t, nil)
	a := live(t, h, token.Token)
	d := f.a.DB
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	unblock := sync.OnceFunc(func() {
		close(release)
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	defer unblock()
	go func() {
		done <- d.Write(t.Context(), func(*db.Tx) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	a.Disconnect()
	eventually(t, func() bool { return d.Stats().QueueLow == 1 })
	eventually(t, func() bool { return d.Stats().QueueLow == 0 })
	// Release the writer after the first clear has timed out.
	row := h.Read(t, "SELECT connected FROM servers WHERE id=?", token.ServerID)[0]
	if row["connected"] != int64(1) {
		t.Fatal("session cleared while the writer was occupied")
	}
	// The same close must eventually clear the row once writes work again.
	unblock()
	eventually(t, func() bool {
		row := h.Read(t, "SELECT connected,session_id FROM servers WHERE id=?", token.ServerID)[0]
		return row["connected"] == int64(0) && row["session_id"] == nil
	})
}

func TestS1_GW_7_PingTimeout(t *testing.T) {
	h, _, token := hub(t, nil)
	ping := make(chan struct{}, 1)
	a := h.WireAgent(t, token.Token, apptest.OnAgentPing(func() bool {
		ping <- struct{}{}
		return false
	}))
	if err := a.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	hello(t, a, h)
	if e := read(t, a); e.Type != "welcome" {
		t.Fatalf("want welcome, got %s", e.Type)
	}
	closed := make(chan error, 1)
	go func() {
		_, err := a.Receive(t.Context())
		closed <- err
	}()
	h.Clock().Advance(20 * time.Second)
	select {
	case <-ping:
	case <-time.After(time.Second):
		t.Fatal("hub did not send a ping")
	}
	h.Clock().Advance(10 * time.Second)
	select {
	case err := <-closed:
		if code := websocket.CloseStatus(err); code != 1011 {
			t.Fatalf("close=%d, want 1011 (%v)", code, err)
		}
	case <-time.After(time.Second):
		t.Fatal("ping deadline did not close the session")
	}
}

func TestS1_GW_8_S1_GW_9_S1_GW_10_CommitBeforeAck(t *testing.T) {
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		if err := g.OnMessage("fixture", func(ctx context.Context, s gateway.Session, _ proto.Envelope) error {
			return s.Write(ctx, func(tx *db.Tx) error {
				if _, err := tx.ExecContext(ctx, "UPDATE counters SET value=2 WHERE name='fail'"); err != nil {
					return err
				}
				return errors.New("rollback")
			})
		}); err != nil {
			return err
		}
		return g.OnReport("fixture", func(ctx context.Context, tx *db.Tx, _ gateway.Peer, id string, _ json.RawMessage) error {
			_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO counters(name,value) VALUES (?,1)", id)
			return err
		})
	})
	h.Exec(t, "INSERT INTO counters(name,value) VALUES ('fail',1)")
	a := live(t, h, token.Token)
	send(t, a, h, "fixture", nil, `{}`)
	expectError(t, a, "internal")
	if got := h.Read(t, "SELECT value FROM counters WHERE name='fail'"); got[0]["value"] != int64(1) {
		t.Fatal("failed write committed")
	}
	send(t, a, h, "report", nil, `{"name":"unregistered","data":{}}`)
	expectError(t, a, "bad_message")
	id := send(t, a, h, "report", nil, `{"name":"fixture","data":{}}`)
	ack := read(t, a)
	if ack.Type != "ack" || ack.Re == nil || *ack.Re != id || len(h.Read(t, "SELECT name FROM counters WHERE name=?", id)) != 1 {
		t.Fatal("ack preceded commit")
	}
	h.Exec(t, "UPDATE servers SET token_gen=token_gen+1 WHERE id=?", token.ServerID)
	send(t, a, h, "report", nil, `{"name":"fixture","data":{}}`)
	closeCode(t, a, proto.CloseRevoked)
	b := live(t, h, token.Token)
	h.Exec(t, "DELETE FROM servers WHERE id=?", token.ServerID)
	send(t, b, h, "report", nil, `{"name":"fixture","data":{}}`)
	closeCode(t, b, proto.CloseDeleted)
	if f.a.Gateway.OnReport("late", nil) == nil {
		t.Fatal("allowed late registration")
	}
}

func TestS1_GW_11_Config(t *testing.T) {
	var value atomic.Value
	value.Store("initial")
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		if err := g.RegisterConfig("z", func(context.Context, string) (any, error) { return value.Load(), nil }); err != nil {
			return err
		}
		return g.RegisterConfig("a", func(context.Context, string) (any, error) { return true, nil })
	})
	a := dial(t, h, token.Token)
	hello(t, a, h)
	welcome := read(t, a)
	if !strings.Contains(string(welcome.Data), `,"z":"initial","a":true}`) {
		t.Fatalf("config order: %s", welcome.Data)
	}
	value.Store("next")
	if err := f.a.Gateway.PushConfig(t.Context(), token.ServerID); err != nil {
		t.Fatal(err)
	}
	config := read(t, a)
	if config.Type != "config" || !strings.HasSuffix(string(config.Data), `,"z":"next","a":true}`) {
		t.Fatalf("push: %s %s", config.Type, config.Data)
	}
	send(t, a, h, "ack", &config.ID, `{}`)
	value.Store(strings.Repeat("x", proto.MaxMessage))
	if err := f.a.Gateway.PushConfig(t.Context(), token.ServerID); !errors.Is(err, proto.ErrTooLarge) {
		t.Fatalf("size error: %v", err)
	}
	closeCode(t, a, 1011)
}

func TestS1_GW_11_PushDuringWelcomeIsNotLost(t *testing.T) {
	var value atomic.Value
	value.Store("initial")
	var calls atomic.Int32
	building, release := make(chan struct{}), make(chan struct{})
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		return g.RegisterConfig("z", func(context.Context, string) (any, error) {
			v := value.Load()
			if calls.Add(1) == 1 {
				close(building)
				<-release
			}
			return v, nil
		})
	})
	a := dial(t, h, token.Token)
	hello(t, a, h)
	<-building
	// The edit commits while the welcome is being built; its push must reach the agent after the welcome.
	value.Store("next")
	pushed := make(chan error, 1)
	go func() { pushed <- f.a.Gateway.PushConfig(context.WithoutCancel(t.Context()), token.ServerID) }()
	var pushErr error
	select {
	case pushErr = <-pushed:
		pushed = nil
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	if welcome := read(t, a); welcome.Type != "welcome" || !strings.Contains(string(welcome.Data), `"z":"initial"`) {
		t.Fatalf("welcome: %s %s", welcome.Type, welcome.Data)
	}
	if config := read(t, a); config.Type != "config" || !strings.Contains(string(config.Data), `"z":"next"`) {
		t.Fatalf("the edit made during the welcome was lost: %s %s", config.Type, config.Data)
	}
	if pushed != nil {
		pushErr = <-pushed
	}
	if pushErr != nil {
		t.Fatalf("push: %v", pushErr)
	}
}

func TestS1_GW_2_S1_GW_12_S1_GW_13_Revocation(t *testing.T) {
	h, f, token := hub(t, nil)
	a := live(t, h, token.Token)
	req, err := http.NewRequestWithContext(t.Context(), "GET", h.URL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token.Token)
	p, cleanup, err := f.a.Gateway.AuthenticateHTTP(req)
	if err != nil || p.ServerID != token.ServerID || p.WorkspaceID != "ws" {
		t.Fatalf("authentication: %+v %v", p, err)
	}
	defer cleanup()
	if err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		if err := workspaces.SetStatus(tx.Context(), tx, "ws", workspaces.Suspended); err != nil {
			return err
		}
		w, err := workspaces.ByID(tx.Context(), tx, "ws")
		if err != nil {
			return err
		}
		return f.a.Workspaces.RunStatusChange(tx.Context(), tx, w, workspaces.Active)
	}); err != nil {
		t.Fatal(err)
	}
	closeCode(t, a, proto.CloseRevoked)
	select {
	case <-req.Context().Done():
	case <-time.After(time.Second):
		t.Fatal("HTTP request not cancelled")
	}
	b := dial(t, h, token.Token)
	closeCode(t, b, proto.CloseRevoked)
}
