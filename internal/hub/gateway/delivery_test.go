package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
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

// sentHook is a hub whose "test.sent" commands are refused by their sent hook while reject is set.
func sentHook(t *testing.T) (h *apptest.Hub, f *fixture, token servers.Enrolled, reject *atomic.Bool, calls *atomic.Int32) {
	t.Helper()
	reject, calls = new(atomic.Bool), new(atomic.Int32)
	h, f, token = hub(t, func(g *gateway.Gateway) error {
		return g.OnSent("test.sent", func(context.Context, *db.Tx, gateway.Peer, string) error {
			calls.Add(1)
			if reject.Load() {
				return errors.New("fixture sent hook failed")
			}
			return nil
		})
	})
	return h, f, token, reject, calls
}

func received(t *testing.T, a *gatewaytest.Agent) <-chan proto.Envelope {
	t.Helper()
	frames := make(chan proto.Envelope, 8)
	go func() {
		for {
			e, err := a.Receive(t.Context())
			if err != nil {
				return
			}
			frames <- e
		}
	}()
	return frames
}

// nextFrame moves the clock slowly: the hub pings every 20 s of it and waits 10 s for the pong.
func nextFrame(t *testing.T, h *apptest.Hub, frames <-chan proto.Envelope) proto.Envelope {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		h.Clock().Advance(100 * time.Millisecond)
		select {
		case e := <-frames:
			return e
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("the command waits for a reconnect")
	return proto.Envelope{}
}

func TestS1_CMD_6_FailedDeliveryIsRetriedWhileConnected(t *testing.T) {
	h, f, token, reject, calls := sentHook(t)
	frames := received(t, live(t, h, token.Token))
	reject.Store(true)
	id, err := f.a.Gateway.Send(t.Context(), token.ServerID, "test.sent", noArgs, gateway.SendOpts{Redeliver: true})
	if err == nil || command(t, h, id)["state"] != "pending" {
		t.Fatalf("failed delivery: %s, %v", id, err)
	}
	reject.Store(false)
	if got := nextFrame(t, h, frames); got.Type != "command" || got.ID != id {
		t.Fatalf("delivered %s %s, want the command %s", got.Type, got.ID, id)
	}
	delivered := calls.Load()
	for range 100 {
		h.Clock().Advance(100 * time.Millisecond)
		time.Sleep(2 * time.Millisecond)
	}
	if len(frames) != 0 || calls.Load() != delivered {
		t.Fatalf("the command was sent again: %d frames, %d more deliveries", len(frames), calls.Load()-delivered)
	}
}

func TestS1_CMD_6_SentCommandIsRepeatedAfterAFailedConnectRound(t *testing.T) {
	h, f, token, reject, calls := sentHook(t)
	// Sent while the agent is offline: only the connect rounds deliver it, one per connection.
	id, _ := f.a.Gateway.Send(t.Context(), token.ServerID, "test.sent", noArgs, gateway.SendOpts{Redeliver: true})
	if frame := checkedCommand(t, live(t, h, token.Token), "test.sent"); frame.ID != id {
		t.Fatalf("first delivery: %s, want %s", frame.ID, id)
	}
	reject.Store(true)
	second := received(t, live(t, h, token.Token))
	eventually(t, func() bool { return calls.Load() == 2 })
	reject.Store(false)
	if got := nextFrame(t, h, second); got.ID != id {
		t.Fatalf("delivered %s %s, want the command %s", got.Type, got.ID, id)
	}
}

func TestS1_GW_11_PushesArriveInOrder(t *testing.T) {
	var value atomic.Int32
	var hold atomic.Bool
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		return g.RegisterConfig("test", func(context.Context, string) (any, error) {
			v := value.Load()
			if hold.Swap(false) {
				close(started)
				<-release
			}
			return v, nil
		})
	})
	defer unblock()
	a := live(t, h, token.Token)
	value.Store(1)
	hold.Store(true)
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- f.a.Gateway.PushConfig(t.Context(), token.ServerID) }()
	<-started
	value.Store(2)
	go func() { second <- f.a.Gateway.PushConfig(t.Context(), token.ServerID) }()
	// Without the lock the second push is sent now, before the first and older one.
	select {
	case err := <-second:
		second <- err
	case <-time.After(200 * time.Millisecond):
	}
	unblock()
	if err := errors.Join(<-first, <-second); err != nil {
		t.Fatal(err)
	}
	var last struct{ Test int32 }
	for range 2 {
		e := read(t, a)
		if e.Type != "config" || json.Unmarshal(e.Data, &last) != nil {
			t.Fatalf("want a config: %+v", e)
		}
	}
	if last.Test != 2 {
		t.Fatalf("the last config holds %d, want the newest edit 2", last.Test)
	}
}

func TestS1_GW_15_TwoAgentsWithOneToken(t *testing.T) {
	h, f, token := hub(t, nil)
	shared := func() bool {
		t.Helper()
		item, err := f.a.Servers.Get(t.Context(), f.a.DB.Reader(), "ws", token.ServerID)
		if err != nil {
			t.Fatal(err)
		}
		return item.TokenShared
	}
	// An agent that lost its network does not answer the close of its old connection.
	for range 4 {
		live(t, h, token.Token)
	}
	if shared() {
		t.Fatal("a server that reconnects is taken for two")
	}
	answering := func() *gatewaytest.Agent {
		a := live(t, h, token.Token)
		go func() {
			for {
				if _, err := a.Receive(t.Context()); err != nil {
					return
				}
			}
		}()
		return a
	}
	answering()
	for range 2 {
		answering()
	}
	time.Sleep(100 * time.Millisecond)
	if shared() {
		t.Fatal("two replacements are enough, a moved server would be flagged")
	}
	answering()
	eventually(t, shared)
	if !f.a.Gateway.Connected(token.ServerID) {
		t.Fatal("the second machine is refused")
	}
	h.Clock().Advance(11 * time.Minute)
	if shared() {
		t.Fatal("the warning stays after the second machine is gone")
	}
}
