package gateway_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/proto"
)

const enrollRoute = "/api/watchet/agent/enroll"

func enrollFor(t *testing.T, h *apptest.Hub, dev *apptest.Client, slug string) servers.Enrolled {
	t.Helper()
	path := "/api/watchet/w/" + slug + "/servers"
	response := dev.Do(http.MethodPost, path, map[string]string{"name": "Lifecycle"})
	if response.Status() != 201 {
		t.Fatalf("create server returned %d %s", response.Status(), response.Code())
	}
	var issue servers.Enrollment
	response.Decode(&issue)
	response = h.Anon().Do(http.MethodPost, enrollRoute, map[string]string{"code": issue.Code, "hostname": "lifecycle"})
	if response.Status() != 200 {
		t.Fatalf("enroll returned %d %s", response.Status(), response.Code())
	}
	var enrolled servers.Enrolled
	response.Decode(&enrolled)
	return enrolled
}

func TestS1_A13_DeleteServerWithIncidentAndCommand(t *testing.T) {
	purged := make(chan string, 2)
	f := &fixture{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(f, &serverLifecycle{purged: purged}))
	seed := h.Seed()
	agent := enrollFor(t, h, seed.Dev, seed.W.Slug)
	commandID, err := f.a.Gateway.Send(t.Context(), agent.ServerID, "test.pending", map[string]any{}, gateway.SendOpts{Redeliver: true})
	if err != nil {
		t.Fatal(err)
	}
	err = f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		return f.a.Alerting.Open(tx.Context(), tx, alerting.Event{
			WorkspaceID: seed.W.ID, SourceType: "server", SourceID: agent.ServerID, SourceName: "Lifecycle",
			Kind: "test_server_down", Severity: alerting.Warning, Reason: "test outage", URL: "/w/" + seed.W.Slug + "/servers",
			At: tx.Now(),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	wire := live(t, h, agent.Token)
	if command := read(t, wire); command.Type != "command" || command.ID != commandID {
		t.Fatal("queued command was not delivered before delete")
	}
	path := "/api/watchet/w/" + seed.W.Slug + "/servers/" + agent.ServerID
	start := clock.Real().Now()
	response := seed.Dev.Do(http.MethodDelete, path, nil, apptest.Confirm("server.delete", agent.ServerID))
	if response.Status() != 204 {
		t.Fatalf("delete returned %d %s", response.Status(), response.Code())
	}
	closeCode(t, wire, proto.CloseDeleted)
	if elapsed := clock.Real().Now().Sub(start); elapsed > time.Second {
		t.Fatalf("delete and close took %s", elapsed)
	}
	select {
	case id := <-purged:
		if id != agent.ServerID {
			t.Fatal("purge hook received the wrong server")
		}
	default:
		t.Fatal("purge hook did not run")
	}
	if len(purged) != 0 {
		t.Fatal("purge hook ran more than once")
	}
	incidents := h.Read(t, "SELECT state,last_reason FROM incidents WHERE source_id=?", agent.ServerID)
	if len(incidents) != 1 || incidents[0]["state"] != "resolved" || incidents[0]["last_reason"] != "server deleted" {
		t.Fatalf("incident after server delete: %v", incidents)
	}
	if len(h.Read(t, "SELECT id FROM servers WHERE id=?", agent.ServerID)) != 0 ||
		len(h.Read(t, "SELECT id FROM agent_commands WHERE id=?", commandID)) != 0 ||
		len(h.Read(t, "SELECT id FROM audit_log WHERE action='server.delete' AND target_id=?", agent.ServerID)) != 1 {
		t.Fatal("server deletion did not remove the server and command and write one audit row")
	}
	rejected := h.Anon().Do(http.MethodGet, wsPath, nil, apptest.Header("Authorization", "Bearer "+agent.Token))
	if rejected.Status() != 401 {
		t.Fatalf("deleted server token returned %d", rejected.Status())
	}
}

type serverLifecycle struct{ purged chan<- string }

func (*serverLifecycle) Name() string { return "server_lifecycle_fixture" }

func (m *serverLifecycle) Register(a *app.App, _ *httpx.Router) error {
	if err := a.Alerting.RegisterKind(alerting.KindSpec{Name: "test_server_down", SourceType: "server", Severity: alerting.Warning, DefaultOn: true}); err != nil {
		return err
	}
	return a.Servers.RegisterPurge("observe", func(_ context.Context, tx *db.Tx, id string) error {
		tx.AfterCommit(func() { m.purged <- id })
		return nil
	})
}

func (*serverLifecycle) Start(context.Context) error { return nil }
func (*serverLifecycle) Stop(context.Context) error  { return nil }

func TestS1_MAT_4_AgentCommandAndHTTPPeerStayInWorkspace(t *testing.T) {
	f := &fixture{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(f))
	seed := h.Seed()
	a := enrollFor(t, h, seed.Dev, seed.W.Slug)
	b := enrollFor(t, h, seed.Other, seed.W2.Slug)
	commandID, err := f.a.Gateway.Send(t.Context(), b.ServerID, "test.pending", map[string]any{},
		gateway.SendOpts{Redeliver: true})
	if err != nil {
		t.Fatal(err)
	}
	wire := live(t, h, a.Token)
	send(t, wire, h, "command_result", &commandID, `{"name":"test.pending","ok":true,"result":{}}`)
	expectError(t, wire, "bad_message")
	rows := h.Read(t, "SELECT state, result FROM agent_commands WHERE id=?", commandID)
	if len(rows) != 1 || rows[0]["state"] != "pending" || rows[0]["result"] != nil {
		t.Fatal("an agent in another workspace changed the pending command")
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/watchet/w/"+seed.W2.Slug+"/servers", nil)
	r.Header.Set("Authorization", "Bearer "+a.Token)
	peer, cleanup, err := f.a.Gateway.AuthenticateHTTP(r)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if peer.WorkspaceID != seed.W.ID || peer.ServerID != a.ServerID {
		t.Fatal("the request path overrode the token's authenticated peer")
	}
}

func TestS1_A14_SuspendAndResumeRetries(t *testing.T) {
	f := &fixture{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(f))
	seed := h.Seed()
	first := enrollFor(t, h, seed.Dev, seed.W.Slug)
	second := enrollFor(t, h, seed.Dev, seed.W.Slug)
	wire := live(t, h, first.Token)
	server := httptest.NewTLSServer(f.a.Router)
	t.Cleanup(server.Close)
	retry := clock.NewFake(h.Clock().Now())
	ready := make(chan struct{}, 2)
	client := &conn.Client{
		Socket: "wss" + strings.TrimPrefix(server.URL, "https") + wsPath, Token: second.Token,
		HTTP: server.Client(), Clock: retry, Hello: conn.Hello("1.2.3", "retry", "linux", "arm64", 1),
		Modules: &module.Registry{}, Ready: func() { ready <- struct{}{} },
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); client.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	awaitReady := func() {
		t.Helper()
		select {
		case <-ready:
		case <-time.After(time.Second):
			t.Fatal("agent did not reach welcome")
		}
	}
	awaitReady()
	transition := func(action string) {
		t.Helper()
		response := seed.Adm.Do(http.MethodPost, "/api/watchet/workspaces/"+seed.W.ID+"/"+action, nil,
			apptest.Confirm("workspace."+action, seed.W.ID))
		if response.Status() != 200 {
			t.Fatalf("%s workspace returned %d %s", action, response.Status(), response.Code())
		}
	}
	suspend := clock.Real().Now()
	transition("suspend")
	closeCode(t, wire, proto.CloseRevoked)
	waitRetry := func() {
		t.Helper()
		deadline := time.NewTimer(time.Second)
		defer deadline.Stop()
		poll := time.NewTicker(5 * time.Millisecond)
		defer poll.Stop()
		for retry.WaitersIn(10*time.Minute) == 0 {
			select {
			case <-poll.C:
			case <-deadline.C:
				t.Fatal("agent did not enter the 10 minute retry")
			}
		}
	}
	waitRetry()
	if elapsed := clock.Real().Now().Sub(suspend); elapsed > time.Second {
		t.Fatalf("suspend and close took %s", elapsed)
	}
	closeCode(t, dial(t, h, first.Token), proto.CloseRevoked)
	transition("resume")
	retry.Advance(10*time.Minute - time.Millisecond)
	if retry.WaitersIn(time.Millisecond) != 1 || f.a.Gateway.Connected(second.ServerID) {
		t.Fatal("agent reconnected early")
	}
	retry.Advance(time.Millisecond)
	awaitReady()
}
