package gateway_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
)

func TestS5_GW_1_BasicAgentAuthentication(t *testing.T) {
	h, f, token := hub(t, nil)
	for _, tc := range []struct {
		name  string
		auth  func(*http.Request)
		allow bool
	}{
		{"basic", func(r *http.Request) { r.SetBasicAuth(token.ServerID, token.Token) }, true},
		{"wrong server", func(r *http.Request) { r.SetBasicAuth("other", token.Token) }, false},
		{"empty server", func(r *http.Request) { r.SetBasicAuth("", token.Token) }, false},
		{"malformed", func(r *http.Request) { r.Header.Set("Authorization", "Basic !") }, false},
		{"bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token.Token) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
			tc.auth(r)
			peer, cleanup, err := f.a.Gateway.AuthenticateHTTP(r)
			if cleanup != nil {
				defer cleanup()
			}
			if tc.allow && (err != nil || peer.ServerID != token.ServerID) || !tc.allow && err == nil {
				t.Fatalf("authentication: %+v, %v", peer, err)
			}
		})
	}
	req := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
	req.SetBasicAuth(token.ServerID, token.Token)
	if res := h.Anon().Do("GET", wsPath, nil, apptest.Header("Authorization", req.Header.Get("Authorization"))); res.Status() != http.StatusUnauthorized {
		t.Fatalf("WebSocket Basic status = %d", res.Status())
	}
	_, release, err := f.a.Gateway.AuthenticateHTTP(req)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	f.a.Gateway.Revoke(token.ServerID, gateway.RevokeToken)
	select {
	case <-req.Context().Done():
	case <-time.After(time.Second):
		t.Fatal("revocation did not cancel Basic request")
	}
}

func TestS5_GW_2_SendTx(t *testing.T) {
	h, f, token := hub(t, nil)
	ctx := t.Context()
	send := func(tx *db.Tx) (string, error) {
		return f.a.Gateway.SendTx(tx.Context(), tx, token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{})
	}
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := send(tx)
		return err
	}); !errors.Is(err, gateway.ErrAgentOffline) {
		t.Fatalf("offline SendTx = %v", err)
	}
	a := live(t, h, token.Token)
	rollback := errors.New("fixture rollback")
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error {
		if _, err := send(tx); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	var committed string
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error {
		var err error
		committed, err = send(tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if frame := checkedCommand(t, a, gateway.AgentInfo); frame.ID != committed {
		t.Fatalf("got command %s, want %s", frame.ID, committed)
	}
	if rows := h.Read(t, "SELECT id,state,sent_ms FROM agent_commands"); len(rows) != 1 || rows[0]["state"] != "sent" {
		t.Fatalf("persisted commands: %v", rows)
	}
}

func TestS5_GW_3_HubFinalResults(t *testing.T) {
	var reject atomic.Bool
	var attempts atomic.Int32
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		return g.OnResult("test.final", func(ctx context.Context, tx *db.Tx, p gateway.Peer, result gateway.CommandResult) error {
			attempts.Add(1)
			row, err := g.GetCommand(ctx, tx, p.WorkspaceID, p.ServerID, result.ID)
			if err != nil || row.State != result.State || row.Error != result.Error || result.Result != nil {
				return errors.New("hook was not called with the transactional final state")
			}
			if reject.Load() {
				return errors.New("fixture result hook failed")
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO counters(name,value) VALUES (?,1)", result.ID)
			return err
		})
	})
	const pending = "00000000000000000000000001"
	h.Exec(t, "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created) VALUES (?,?,'test.final','pending',10,?)",
		pending, token.ServerID, h.Clock().Now().UnixMilli())
	reject.Store(true)
	h.Clock().Advance(35 * time.Second)
	eventually(t, func() bool { return attempts.Load() == 1 })
	if row := command(t, h, pending); row["state"] != "pending" {
		t.Fatalf("failed hook committed: %v", row)
	}
	reject.Store(false)
	h.Clock().Advance(5 * time.Second)
	eventually(t, func() bool { return command(t, h, pending)["error"] == "not delivered" })
	ctx := t.Context()
	expired, err := f.a.Gateway.Send(ctx, token.ServerID, "test.final", noArgs, gateway.SendOpts{Redeliver: true, Until: h.Clock().Now().Add(5 * time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	h.Clock().Advance(5 * time.Second)
	eventually(t, func() bool { return command(t, h, expired)["error"] == "agent offline" })
	const sent = "00000000000000000000000002"
	h.Exec(t, "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created,sent_ms) VALUES (?,?,'test.final','sent',1,?,?)",
		sent, token.ServerID, h.Clock().Now().UnixMilli(), h.Clock().Now().UnixMilli())
	h.Clock().Advance(35 * time.Second)
	eventually(t, func() bool { return command(t, h, sent)["state"] == "outcome_unknown" })
	const startup = "00000000000000000000000003"
	h.Exec(t, "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created) VALUES (?,?,'test.final','pending',10,?)",
		startup, token.ServerID, h.Clock().Now().UnixMilli())
	h.Restart()
	if row := command(t, h, startup); row["error"] != "hub restarted" {
		t.Fatalf("startup state: %v", row)
	}
	if rows := h.Read(t, "SELECT name FROM counters WHERE name IN (?,?,?,?)", pending, expired, sent, startup); len(rows) != 4 {
		t.Fatalf("committed hooks: %v", rows)
	}
}

func TestS5_GW_4_SentHookAndRedelivery(t *testing.T) {
	var reject atomic.Bool
	// accepted counts deliveries the hook let through. Rejected ones are not counted: the session's startup
	// redelivery may race the test's Send and retry the pending command once more while the hook still rejects.
	var accepted atomic.Int32
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		return g.OnSent("test.sent", func(ctx context.Context, tx *db.Tx, p gateway.Peer, id string) error {
			row, err := g.GetCommand(ctx, tx, p.WorkspaceID, p.ServerID, id)
			if err != nil || row.State != "sent" || row.SentMS == nil || *row.SentMS != tx.Now().UnixMilli() {
				return errors.New("hook did not see sent state")
			}
			if reject.Load() {
				return errors.New("fixture sent hook failed")
			}
			accepted.Add(1)
			return nil
		})
	})
	a := live(t, h, token.Token)
	reject.Store(true)
	id, err := f.a.Gateway.Send(t.Context(), token.ServerID, "test.sent", noArgs, gateway.SendOpts{Redeliver: true})
	if err == nil || command(t, h, id)["state"] != "pending" {
		t.Fatalf("failed hook: %s, %v", id, err)
	}
	a.Disconnect()
	eventually(t, func() bool { return !f.a.Gateway.Connected(token.ServerID) })
	reject.Store(false)
	a = live(t, h, token.Token)
	if frame := checkedCommand(t, a, "test.sent"); frame.ID != id {
		t.Fatalf("retried command %s, want %s", frame.ID, id)
	}
	a.Disconnect()
	eventually(t, func() bool { return !f.a.Gateway.Connected(token.ServerID) })
	h.Clock().Advance(time.Second)
	a = live(t, h, token.Token)
	if frame := checkedCommand(t, a, "test.sent"); frame.ID != id || accepted.Load() != 2 {
		t.Fatalf("redelivery = %s, accepted hooks=%d", frame.ID, accepted.Load())
	}
}

func TestS5_API_9_AgentSelf(t *testing.T) {
	f := &fixture{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(f))
	const path = "/api/watchet/agent/self"
	actors := h.Seed()
	token := enrolled(t, f, actors.W.ID)
	for _, client := range []*apptest.Client{h.Anon(), actors.Adm, actors.Dev, actors.Obs, actors.Other} {
		if response := client.Do(http.MethodGet, path, nil); response.Status() != 401 {
			t.Fatalf("non-agent status = %d", response.Status())
		}
	}
	var body struct {
		ServerID string  `json:"server_id"`
		RepoURL  *string `json:"repo_url"`
	}
	response := h.Anon().Do(http.MethodGet, path, nil, apptest.Header("Authorization", "Bearer "+token.Token))
	response.Decode(&body)
	if response.Status() != 200 || body.ServerID != token.ServerID {
		t.Fatalf("agent self: status=%d, server=%s", response.Status(), body.ServerID)
	}
	machine := f.a.Config.MachineURL
	if machine != "" && (body.RepoURL == nil || *body.RepoURL != machine+"/api/watchet/restic/"+token.ServerID+"/") ||
		machine == "" && body.RepoURL != nil {
		t.Fatalf("agent repository URL = %v, machine origin = %s", body.RepoURL, machine)
	}
}

func TestS1_CMD_6_FailedRedeliveryDoesNotBlockLaterCommands(t *testing.T) {
	var reject atomic.Bool
	reject.Store(true)
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		return g.OnSent("test.sent", func(context.Context, *db.Tx, gateway.Peer, string) error {
			if reject.Load() {
				return errors.New("fixture sent hook failed")
			}
			return nil
		})
	})
	blocked, _ := f.a.Gateway.Send(t.Context(), token.ServerID, "test.sent", noArgs, gateway.SendOpts{Redeliver: true})
	h.Clock().Advance(time.Millisecond)
	later, _ := f.a.Gateway.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{Redeliver: true})
	if blocked == "" || later == "" {
		t.Fatalf("queued commands %q %q", blocked, later)
	}
	a := live(t, h, token.Token)
	if frame := checkedCommand(t, a, gateway.AgentInfo); frame.ID != later {
		t.Fatalf("delivered %s, want %s", frame.ID, later)
	}
	if state := command(t, h, blocked)["state"]; state != "pending" {
		t.Fatalf("the failed command is %v, want pending until the next connect", state)
	}
}
