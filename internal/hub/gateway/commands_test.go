package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/proto"
)

var noArgs = struct{}{}

func TestS1_CMD_1_S1_CMD_2_ValidateAndQueue(t *testing.T) {
	h, f, token := hub(t, nil)
	g := f.a.Gateway
	for _, c := range []struct {
		name string
		args any
		opt  gateway.SendOpts
	}{
		{"BAD.name", noArgs, gateway.SendOpts{}},
		{"agent.update", noArgs, gateway.SendOpts{}},
		{"agent.info", nil, gateway.SendOpts{}},
		{"agent.info", map[string]string{"large": strings.Repeat("a", 65536)}, gateway.SendOpts{}},
		{"agent.info", noArgs, gateway.SendOpts{TimeoutS: -1}},
		{"agent.info", noArgs, gateway.SendOpts{TimeoutS: 86401}},
		{"agent.info", noArgs, gateway.SendOpts{Until: h.Clock().Now().Add(time.Hour)}},
		{"agent.info", noArgs, gateway.SendOpts{Redeliver: true, Until: h.Clock().Now()}},
	} {
		if _, err := g.Send(t.Context(), token.ServerID, c.name, c.args, c.opt); !errors.Is(err, gateway.ErrInvalidCommand) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := g.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{}); !errors.Is(err, gateway.ErrAgentOffline) {
		t.Fatalf("offline send: %v", err)
	}
	if len(h.Read(t, "SELECT id FROM agent_commands")) != 0 {
		t.Fatal("invalid send became durable")
	}
	id, err := g.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{Redeliver: true})
	if err != nil {
		t.Fatal(err)
	}
	if row := command(t, h, id); row["state"] != "pending" || row["timeout_s"] != int64(30) || row["redeliver"] != int64(1) {
		t.Fatalf("queue options: %v", row)
	}
}

func command(t *testing.T, h *apptest.Hub, id string) map[string]any {
	t.Helper()
	rows := h.Read(t, "SELECT * FROM agent_commands WHERE id=?", id)
	if len(rows) != 1 {
		t.Fatalf("command row count: %d", len(rows))
	}
	return rows[0]
}

func checkedCommand(t *testing.T, a *gatewaytest.Agent, name string) proto.Envelope {
	t.Helper()
	e := read(t, a)
	var data proto.Command
	if e.Type != "command" || json.Unmarshal(e.Data, &data) != nil || data.Name != name {
		t.Fatalf("command=%s %s", e.Type, e.Data)
	}
	return e
}

func resultFrame(t *testing.T, a *gatewaytest.Agent, h *apptest.Hub, id string) string {
	t.Helper()
	return send(t, a, h, "command_result", &id, `{"name":"agent.info","ok":true,"started_at":1,"finished_at":2,"result":{"agent_version":"1.0.0","uptime_s":20,"modules":[],"spool_entries":0,"spool_dropped":0,"protocol":1},"error":null}`)
}

func expectAck(t *testing.T, a *gatewaytest.Agent, id string) {
	t.Helper()
	e := read(t, a)
	if e.Type != "ack" || e.Re == nil || *e.Re != id {
		t.Fatalf("expected ack for %s, got %+v", id, e)
	}
}

func TestS1_CMD_3_S1_CMD_8_ResultTransactionAndCall(t *testing.T) {
	var rejected atomic.Bool
	rejected.Store(true)
	progress := make(chan gateway.ProgressEvent, 4)
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		if err := g.OnProgress("agent.info", func(event gateway.ProgressEvent) { progress <- event }); err != nil {
			return err
		}
		return g.OnResult("agent.info", func(ctx context.Context, tx *db.Tx, _ gateway.Peer, res gateway.CommandResult) error {
			if _, err := tx.ExecContext(ctx, "INSERT INTO counters(name,value) VALUES (?,1)", res.ID); err != nil {
				return err
			}
			if rejected.Load() {
				return errors.New("injected result rollback")
			}
			return nil
		})
	})
	a := live(t, h, token.Token)
	h.Exec(t, "INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('other','Other','other',1,1)")
	other := enrolled(t, f, "other")
	wrong := live(t, h, other.Token)
	result := make(chan gateway.CommandResult, 1)
	go func() {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		res, err := f.a.Gateway.Call(ctx, token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{})
		if err != nil {
			t.Error(err)
		}
		result <- res
	}()
	c := checkedCommand(t, a, "agent.info")
	if row := command(t, h, c.ID); row["state"] != "sent" {
		t.Fatal("command did not enter sent state")
	}
	resultFrame(t, wrong, h, c.ID)
	expectError(t, wrong, "bad_message")
	if row := command(t, h, c.ID); row["state"] != "sent" {
		t.Fatal("foreign result changed row")
	}
	send(t, a, h, "command_ack", &c.ID, `{}`)
	send(t, a, h, "command_progress", &c.ID, `{"percent":1}`)
	select {
	case event := <-progress:
		if event.ID != c.ID || event.ServerID != token.ServerID {
			t.Fatalf("bad progress: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("progress was not published")
	}
	if row := command(t, h, c.ID); row["state"] != "acked" || row["last_progress_ms"] == nil {
		t.Fatalf("command did not record ack and progress: %v", row)
	}
	resultFrame(t, a, h, c.ID)
	expectError(t, a, "internal")
	if row := command(t, h, c.ID); row["state"] != "acked" || len(h.Read(t, "SELECT name FROM counters WHERE name=?", c.ID)) != 0 {
		t.Fatal("result and hook did not roll back")
	}
	rejected.Store(false)
	expectAck(t, a, resultFrame(t, a, h, c.ID))
	select {
	case res := <-result:
		if res.ID != c.ID || res.State != "done" || !strings.Contains(string(res.Result), `"uptime_s":20`) {
			t.Fatalf("bad call result: %+v", res)
		}
	case <-time.After(time.Second):
		t.Fatal("call did not wake")
	}
	expectAck(t, a, resultFrame(t, a, h, c.ID))
	if len(h.Read(t, "SELECT name FROM counters WHERE name=?", c.ID)) != 1 {
		t.Fatal("duplicate result reran handler")
	}
}

func TestS1_CMD_4_S1_CMD_5_TimeoutAndLateResult(t *testing.T) {
	h, f, token := hub(t, nil)
	a := live(t, h, token.Token)
	id, err := f.a.Gateway.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{TimeoutS: 1})
	if err != nil {
		t.Fatal(err)
	}
	checkedCommand(t, a, "agent.info")
	h.Clock().Advance(15 * time.Second)
	send(t, a, h, "command_progress", &id, `{"percent":50}`)
	eventually(t, func() bool { return command(t, h, id)["last_progress_ms"] != nil })
	// Read concurrently to respond to the heartbeat while the fake clock advances.
	result := make(chan error, 1)
	go func() { _, err := a.Receive(t.Context()); result <- err }()
	h.Clock().Advance(17 * time.Second)
	if state := command(t, h, id)["state"]; state != "sent" {
		t.Fatalf("progress did not restart timer: %v", state)
	}
	eventually(t, func() bool {
		rows := h.Read(t, "SELECT last_seen_ms FROM servers WHERE id=?", token.ServerID)
		return rows[0]["last_seen_ms"] == h.Clock().Now().UnixMilli()
	})
	h.Clock().Advance(16 * time.Second)
	eventually(t, func() bool { return command(t, h, id)["state"] == "outcome_unknown" })
	resultFrame(t, a, h, id)
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("no late result ack")
	}
	if state := command(t, h, id)["state"]; state != "done" {
		t.Fatalf("late result state=%v", state)
	}
	a.Disconnect()
	eventually(t, func() bool { return !f.a.Gateway.Connected(token.ServerID) })
	queued, err := f.a.Gateway.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{Redeliver: true, Until: h.Clock().Now().Add(5 * time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	h.Clock().Advance(5 * time.Second)
	eventually(t, func() bool { return command(t, h, queued)["state"] == "failed" })
}

func TestS1_CMD_6_S1_CMD_7_RestartAndRedelivery(t *testing.T) {
	h, f, token := hub(t, nil)
	a := live(t, h, token.Token)
	sent, err := f.a.Gateway.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{Redeliver: true})
	if err != nil {
		t.Fatal(err)
	}
	checkedCommand(t, a, "agent.info")
	a.Disconnect()
	eventually(t, func() bool { return !f.a.Gateway.Connected(token.ServerID) })
	h.Clock().Advance(time.Second)
	queued, err := f.a.Gateway.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{Redeliver: true})
	if err != nil {
		t.Fatal(err)
	}
	const doomed = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	h.Exec(t, "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created) VALUES (?,?,'agent.info','pending',30,1)", doomed, token.ServerID)
	h.Restart()
	if row := command(t, h, doomed); row["state"] != "failed" || row["error"] != "hub restarted" {
		t.Fatalf("restart pending state: %v", row)
	}
	a = live(t, h, token.Token)
	one, two := checkedCommand(t, a, "agent.info"), checkedCommand(t, a, "agent.info")
	if one.ID != sent || two.ID != queued {
		t.Fatalf("redelivery order: %s, %s", one.ID, two.ID)
	}
}

func TestS1_CMD_7_RestartKeepsInFlightTimeouts(t *testing.T) {
	h, f, token := hub(t, nil)
	a := live(t, h, token.Token)
	submit := func() string {
		t.Helper()
		id, err := f.a.Gateway.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{TimeoutS: 10})
		if err != nil {
			t.Fatal(err)
		}
		if checkedCommand(t, a, "agent.info").ID != id {
			t.Fatal("agent received a different command")
		}
		return id
	}
	// Deadlines are the latest persisted time + timeout_s (10) + 30 s. With t0 the
	// submit time: sent expires after t0+40, acked after t0+50, recent after t0+55.
	sent, acked := submit(), submit()
	h.Clock().Advance(10 * time.Second)
	send(t, a, h, "command_ack", &acked, "{}")
	eventually(t, func() bool { return command(t, h, acked)["state"] == "acked" })
	h.Clock().Advance(5 * time.Second)
	recent := submit()
	timestamps := make(map[string]map[string]any)
	for _, id := range []string{sent, acked, recent} {
		timestamps[id] = command(t, h, id)
	}
	a.Disconnect()
	h.Restart()
	for id, before := range timestamps {
		after := command(t, h, id)
		for _, key := range []string{"state", "sent_ms", "acked_ms"} {
			if after[key] != before[key] {
				t.Errorf("%s changed on restart for %s: got %v, want %v", key, id, after[key], before[key])
			}
		}
	}
	h.Clock().Advance(30 * time.Second) // t0+45: only sent_ms has passed its deadline
	eventually(t, func() bool { return command(t, h, sent)["state"] == "outcome_unknown" })
	if state := command(t, h, acked)["state"]; state != "acked" {
		t.Fatalf("acked command state at t0+45 = %v, want acked (its deadline counts from acked_ms)", state)
	}
	h.Clock().Advance(6 * time.Second) // t0+51: acked_ms has passed too
	eventually(t, func() bool { return command(t, h, acked)["state"] == "outcome_unknown" })
	if state := command(t, h, recent)["state"]; state != "sent" {
		t.Fatalf("recent command state = %v, want sent", state)
	}
}

func TestS1_DB_11_S1_A16_CommandResultRedactsEscapedCredential(t *testing.T) {
	h, f, token := hub(t, nil)
	a := live(t, h, token.Token)
	id, err := f.a.Gateway.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{})
	if err != nil {
		t.Fatal(err)
	}
	checkedCommand(t, a, "agent.info")
	canary := strings.Repeat("A", 43)
	frame := send(t, a, h, "command_result", &id, `{"name":"agent.info","ok":true,"started_at":1,"finished_at":2,"result":{"literal":"wta_`+canary+`","escaped":"w\u0074a_`+canary+`"}}`)
	expectAck(t, a, frame)
	var result map[string]string
	raw, ok := command(t, h, id)["result"].(string)
	if !ok || json.Unmarshal([]byte(raw), &result) != nil || result["literal"] != "wta_***" || result["escaped"] != "wta_***" {
		t.Fatal("stored result did not redact both credential spellings")
	}
}

func TestListCommandsOmitsLargeResults(t *testing.T) {
	h, f, token := hub(t, nil)
	small, large := `{"text":"`+strings.Repeat("a", 4085)+`"}`, `{"text":"`+strings.Repeat("a", 4086)+`"}`
	for i, result := range []string{small, large} {
		h.Exec(t, "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created,finished_ms,result) VALUES (?,?,'agent.info','done',30,?,1,?)",
			db.NewID(h.Clock()), token.ServerID, i, result)
	}
	workspace := h.Read(t, "SELECT workspace_id FROM servers WHERE id=?", token.ServerID)[0]["workspace_id"].(string)
	page, err := f.a.Gateway.ListCommands(t.Context(), workspace, token.ServerID, servers.CommandFilter{}, 0, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || string(page[0].Result) != `{"omitted_bytes":4097}` || string(page[1].Result) != small {
		t.Fatalf("list: %v", page)
	}
}

func TestS1_CMD_9_MaintenancePrune(t *testing.T) {
	h, _, token := hub(t, nil)
	h.AwaitHourlyMetrics(t)
	now := h.Clock().Now().UnixMilli()
	for i, state := range []string{"pending", "sent", "acked", "done", "failed", "outcome_unknown"} {
		var sent, acked, finished any
		if state == "sent" || state == "acked" {
			sent = now
		}
		if state == "acked" {
			acked = now
		}
		if i >= 3 {
			finished = h.Clock().Now().AddDate(0, 0, -31).UnixMilli()
		}
		h.Exec(t, "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created,sent_ms,acked_ms,finished_ms) VALUES (?,?,'agent.info',?,30,?,?,?,?)",
			db.NewID(h.Clock()), token.ServerID, state, now, sent, acked, finished)
	}
	if err := h.RunJob("maintenance_hourly"); err != nil {
		t.Fatal(err)
	}
	if got := h.Read(t, "SELECT state FROM agent_commands ORDER BY state"); len(got) != 3 || got[0]["state"] != "acked" || got[1]["state"] != "pending" || got[2]["state"] != "sent" {
		t.Fatalf("prune: %v", got)
	}
}

func TestS7_API_2_UpdateProgress(t *testing.T) {
	events := make(chan gateway.ProgressEvent, 3)
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		return g.OnProgress("agent.update", func(e gateway.ProgressEvent) { events <- e })
	})
	a := live(t, h, token.Token)
	id, err := f.a.Gateway.Send(t.Context(), token.ServerID, "agent.update", map[string]string{"version": "2.0.0"}, gateway.SendOpts{Redeliver: true, Until: h.Clock().Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if checkedCommand(t, a, "agent.update").ID != id {
		t.Fatal("command ID changed")
	}
	send(t, a, h, "command_ack", &id, "{}")
	for _, phase := range []string{"downloading", "verifying", "restarting"} {
		data := `{"phase":"` + phase + `"}`
		send(t, a, h, "command_progress", &id, data)
		select {
		case <-events:
		case <-time.After(time.Second):
			t.Fatal("missing progress")
		}
		if row := command(t, h, id); row["state"] != "acked" || row["result"] != data {
			t.Fatal(row)
		}
	}
	reply := send(t, a, h, "command_result", &id, `{"name":"agent.update","ok":true,"started_at":1,"finished_at":2,"result":{"version":"2.0.0"},"error":null}`)
	// The session-start redelivery may race the live send and deliver the command once more; delivery is at
	// least once and the agent deduplicates by ID.
	e := read(t, a)
	for e.Type == "command" && e.ID == id {
		e = read(t, a)
	}
	if e.Type != "ack" || e.Re == nil || *e.Re != reply {
		t.Fatalf("expected ack for %s, got %+v", reply, e)
	}
	if row := command(t, h, id); row["state"] != "done" {
		t.Fatal(row)
	}
}
