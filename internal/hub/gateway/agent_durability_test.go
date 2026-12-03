package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS1_AGT_14_S1_CMD_8_ResendAfterFailedCommit(t *testing.T) {
	var writes atomic.Int32
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		return g.OnResult(gateway.AgentInfo, func(ctx context.Context, tx *db.Tx, _ gateway.Peer, res gateway.CommandResult) error {
			if _, err := tx.ExecContext(ctx, "INSERT INTO counters(name,value) VALUES (?,1)", res.ID); err != nil {
				return err
			}
			if writes.Add(1) == 1 {
				return errors.New("injected result write failure")
			}
			return nil
		})
	})
	var calls atomic.Int32
	a := h.Agent(t, token.ServerID, token.Token, apptest.AgentCommand("test.echo", agentcmd.Spec{
		Recovery: agentcmd.Rerun,
		Run: func(context.Context, json.RawMessage, func(any)) (any, error) {
			calls.Add(1)
			return struct{}{}, nil
		},
	}))
	if err := a.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	a.HoldNext("command", release)
	scripted, err := f.a.Gateway.Send(t.Context(), token.ServerID, "test.echo", noArgs, gateway.SendOpts{})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		for _, frame := range a.Received() {
			if frame.ID == scripted {
				return true
			}
		}
		return false
	})
	if calls.Load() != 0 {
		t.Fatal("held command ran before release")
	}
	close(release)
	eventually(t, func() bool { return command(t, h, scripted)["state"] == "done" })
	id, err := f.a.Gateway.Send(t.Context(), token.ServerID, gateway.AgentInfo, noArgs, gateway.SendOpts{})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		for _, e := range a.Received() {
			if e.Type == "error" && e.Re != nil {
				return true
			}
		}
		return false
	})
	var result string
	for _, e := range a.Sent() {
		if e.Type == "command_result" {
			result = e.ID
		}
	}
	if result == "" || command(t, h, id)["state"] != "acked" {
		t.Fatal("result was not rolled back")
	}
	a.DropNextAck()
	if err := a.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		for _, e := range a.Received() {
			if e.Type == "ack" && e.Re != nil && *e.Re == result {
				return true
			}
		}
		return false
	})
	if row := command(t, h, id); row["state"] != "done" || writes.Load() != 2 {
		t.Fatal(row)
	}
	if rows := h.Read(t, "SELECT value FROM counters WHERE name=?", id); len(rows) != 1 {
		t.Fatal(rows)
	}
	if err := a.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	replayed := 0
	for _, frame := range a.Sent() {
		if frame.Type == "command_result" && frame.ID == result {
			replayed++
		}
	}
	if replayed != 3 || calls.Load() != 1 || writes.Load() != 2 {
		t.Fatalf("result sends=%d, scripted runs=%d, result writes=%d", replayed, calls.Load(), writes.Load())
	}
}

func TestS1_WIRE_4_AgentServicesAreWiredAndFrozen(t *testing.T) {
	_, f, token := hub(t, nil)
	serverIndex, gatewayIndex := -1, -1
	for i, m := range app.Modules() {
		switch m.Name() {
		case "servers":
			serverIndex = i
		case "gateway":
			gatewayIndex = i
		}
	}
	if serverIndex < 0 || gatewayIndex <= serverIndex || token.ServerID == "" {
		t.Fatal("agent services did not register in order")
	}
	if err := f.a.Gateway.OnMessage("late", func(context.Context, gateway.Session, proto.Envelope) error {
		return nil
	}); err == nil {
		t.Fatal("gateway registry was not frozen")
	}
	if err := f.a.Servers.RegisterPurge("late", func(context.Context, *db.Tx, string) error { return nil }); err == nil {
		t.Fatal("server registry was not frozen")
	}
}
