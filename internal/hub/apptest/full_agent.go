package apptest

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/proto"
)

type AgentOption func(*TestAgent)

func AgentCommand(name string, spec agentcmd.Spec) AgentOption {
	return func(a *TestAgent) { a.commands[name] = spec }
}

func AgentModule(m module.Module) AgentOption {
	return func(a *TestAgent) { a.modules = append(a.modules, m) }
}

type TestAgent struct {
	t                *testing.T
	hub              *Hub
	dir, token       string
	commands         map[string]agentcmd.Spec
	modules          []module.Module
	client           *conn.Client
	stop, disconnect context.CancelFunc
	done             chan struct{}

	mu             sync.Mutex
	sent, received []proto.Envelope
	dropAck        bool
	holdType       string
	release        <-chan struct{}
}

func (h *Hub) Agent(t *testing.T, _ string, token string, opts ...AgentOption) *TestAgent {
	t.Helper()
	if !h.agents {
		t.Fatal("agent fixture requires WithAgents")
	}
	a := &TestAgent{t: t, hub: h, dir: t.TempDir(), token: token, commands: make(map[string]agentcmd.Spec)}
	for _, opt := range opts {
		opt(a)
	}
	a.start(t.Context())
	t.Cleanup(func() { a.Disconnect(); a.stop() })
	return a
}

func (a *TestAgent) start(parent context.Context) {
	a.t.Helper()
	ctx, stop := context.WithCancel(parent)
	a.stop = stop
	a.client = &conn.Client{
		Socket: "wss" + strings.TrimPrefix(a.hub.URL(), "https") + "/api/watchet/agent/ws",
		Token:  a.token, HTTP: a.hub.server.Client(), Clock: a.hub.Clock(), Hello: conn.Hello("dev", "test", "linux", "arm64", 1),
		Modules: &module.Registry{}, Receive: a.receive, Sent: func(e proto.Envelope) { a.mu.Lock(); a.sent = append(a.sent, e); a.mu.Unlock() },
	}
	for _, m := range a.modules {
		if err := a.client.Modules.Register(m); err != nil {
			a.t.Fatal(err)
		}
	}
	registry := &agentcmd.Registry{}
	for name, spec := range a.commands {
		if err := registry.Register(name, spec); err != nil {
			a.t.Fatal(err)
		}
	}
	if err := agentcmd.Start(ctx, a.client, a.dir, registry); err != nil {
		a.t.Fatal(err)
	}
}

func (a *TestAgent) Connect(ctx context.Context) error {
	if a.disconnect != nil {
		return errors.New("test agent already running")
	}
	session, cancel := context.WithCancel(ctx)
	a.disconnect = cancel
	ready := make(chan struct{})
	finished := make(chan error, 1)
	a.done = make(chan struct{})
	done := a.done
	client := a.client
	client.Ready = func() { close(ready) }
	go func() { defer close(done); finished <- client.Connect(session) }()
	select {
	case <-ready:
		return nil
	case err := <-finished:
		a.Disconnect()
		return err
	case <-ctx.Done():
		a.Disconnect()
		return ctx.Err()
	}
}

func (a *TestAgent) Disconnect() {
	if a.disconnect != nil {
		a.disconnect()
		<-a.done
		a.disconnect = nil
	}
}

func (a *TestAgent) Restart(ctx context.Context) error {
	a.Disconnect()
	a.stop()
	a.start(ctx)
	return a.Connect(ctx)
}

func (a *TestAgent) Sent() []proto.Envelope {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]proto.Envelope(nil), a.sent...)
}

func (a *TestAgent) Received() []proto.Envelope {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]proto.Envelope(nil), a.received...)
}

func (a *TestAgent) DropNextAck() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dropAck = true
}

// HoldNext pauses processing one inbound frame until release is closed.
func (a *TestAgent) HoldNext(typ string, release <-chan struct{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.holdType, a.release = typ, release
}

func (a *TestAgent) receive(ctx context.Context, e proto.Envelope) bool {
	a.mu.Lock()
	a.received = append(a.received, e)
	drop := e.Type == "ack" && a.dropAck
	if drop {
		a.dropAck = false
	}
	var release <-chan struct{}
	if e.Type == a.holdType {
		release = a.release
		a.holdType, a.release = "", nil
	}
	a.mu.Unlock()
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return false
		}
	}
	return !drop
}

// Enroll creates a server as the fixture developer and exchanges its code at the enrollment endpoint.
func (h *Hub) Enroll(t *testing.T, ws string) (serverID, token string) {
	t.Helper()
	creation := h.Login(AdminEmail, Password).Do(http.MethodPost, apiRoot+"/w/"+ws+"/servers", map[string]string{"name": "Test agent"})
	if creation.Status() != http.StatusCreated {
		t.Fatalf("create test server: %d %s", creation.Status(), creation.Code())
	}
	var issue struct {
		Code string `json:"enroll_code"`
	}
	creation.Decode(&issue)
	response := h.Anon().Do(http.MethodPost, apiRoot+"/agent/enroll", map[string]string{"code": issue.Code, "hostname": "test"})
	if response.Status() != http.StatusOK {
		t.Fatalf("enroll test server: %d %s", response.Status(), response.Code())
	}
	var enrolled struct {
		ID    string `json:"server_id"`
		Token string
	}
	response.Decode(&enrolled)
	return enrolled.ID, enrolled.Token
}
