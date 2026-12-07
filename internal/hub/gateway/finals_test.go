package gateway

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS5_GW_3_FrameFailureRetriesTheFinalState(t *testing.T) {
	d := testDB(t)
	c := clock.NewFake(time.Unix(100, 0))
	g := New(d, c, slog.Default())
	ctx := t.Context()
	var attempts atomic.Int32
	if err := g.OnResult(AgentInfo, func(ctx context.Context, tx *db.Tx, peer Peer, final CommandResult) error {
		row, err := g.GetCommand(ctx, tx, peer.WorkspaceID, peer.ServerID, final.ID)
		if err != nil || row.State != "failed" || final.Error != "agent offline" || final.Result != nil {
			return errors.New("incorrect frame failure outcome in result hook")
		}
		if attempts.Add(1) == 1 {
			return errors.New("fixture rollback")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := g.Stop(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	peer := Peer{ServerID: "server", WorkspaceID: "one"}
	s := &session{g: g, peer: peer, id: db.NewID(c), version: 1}
	row, err := g.newCommand(AgentInfo, struct{}{}, SendOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE servers SET token_hash=zeroblob(32), token_prefix='wta_12345678' WHERE id='server'"); err != nil {
			return err
		}
		if err := recordHello(ctx, tx, peer, s.id, "1.2.3", "{}", "[]"); err != nil {
			return err
		}
		return insertCommand(ctx, tx, peer, row)
	}); err != nil {
		t.Fatal(err)
	}
	// The session owns the stored row, but lost its readiness before the frame write.
	if err := s.deliver(ctx, row, false); !errors.Is(err, ErrAgentOffline) {
		t.Fatalf("delivery failure = %v", err)
	}
	if got, err := getCommand(ctx, d.Reader(), peer, row.ID); err != nil || got.State != "sent" || attempts.Load() != 1 {
		t.Fatalf("failed hook did not roll back: %s, %v, attempts %d", got.State, err, attempts.Load())
	}
	c.Advance(5 * time.Second)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		got, err := getCommand(ctx, d.Reader(), peer, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State == "failed" && got.Error == "agent offline" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("sweeper did not retry the frame failure")
}
