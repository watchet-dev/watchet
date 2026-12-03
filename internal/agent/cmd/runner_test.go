package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

type recorder struct {
	*conn.Client
	events chan proto.Envelope
}

func (r recorder) Send(_ context.Context, e proto.Envelope) error    { r.events <- e; return nil }
func (r recorder) Durable(_ context.Context, e proto.Envelope) error { r.events <- e; return nil }

func next(t *testing.T, r recorder) proto.Envelope {
	t.Helper()
	ctx, cancel := clock.WithTimeout(t.Context(), clock.Real(), 3*time.Second)
	defer cancel()
	select {
	case e := <-r.events:
		return e
	case <-ctx.Done():
		t.Fatal("no command frame")
		return proto.Envelope{}
	}
}

func message(i int, name string) proto.Envelope {
	return proto.Envelope{V: 1, Type: "command", ID: fmt.Sprintf("%026d", i), Data: json.RawMessage(fmt.Sprintf("{\"name\":%q,\"args\":{},\"timeout_s\":10}", name))}
}

func TestS1_AGT_9_DeduplicationAndBusy(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 32)}
	var registry Registry
	if err := registry.Register("test.wait", Spec{Run: func(ctx context.Context, _ json.RawMessage, _ func(any)) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, Recovery: Rerun}); err != nil {
		t.Fatal(err)
	}
	r, err := Open(t.Context(), t.TempDir(), c, &registry, out)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		r.Handle(message(i, "test.wait"))
		if got := next(t, out); got.Type != "command_ack" {
			t.Fatal(got.Type)
		}
	}
	r.Handle(message(0, "test.wait"))
	if got := next(t, out); got.Type != "command_ack" {
		t.Fatal(got.Type)
	}
	r.Handle(message(4, "test.wait"))
	assertCode(t, next(t, out), proto.CodeBusy)
	r.Handle(message(5, "missing.command"))
	assertCode(t, next(t, out), proto.CodeUnknownCommand)
	c.Advance(10 * time.Second)
	finished := map[string]string{}
	for range 4 {
		got := next(t, out)
		assertCode(t, got, proto.CodeTimeout)
		finished[*got.Re] = got.ID
	}
	r.Handle(message(0, "test.wait"))
	replay := next(t, out)
	if finished[*replay.Re] != replay.ID {
		t.Fatal("duplicate changed result ID")
	}
}

func assertCode(t *testing.T, e proto.Envelope, want string) {
	t.Helper()
	var result proto.CommandResult
	if e.Type != "command_result" || json.Unmarshal(e.Data, &result) != nil || result.Error == nil || result.Error.Code != want {
		t.Fatalf("%s %s, want %s", e.Type, e.Data, want)
	}
}
