package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestS1_A16_JournalAndResultRedactEscapedCredential(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 8)}
	release := make(chan struct{})
	var registry Registry
	if err := registry.Register("test.redact", Spec{Recovery: Rerun, Run: func(ctx context.Context, args json.RawMessage, _ func(any)) (any, error) {
		select {
		case <-release:
			return args, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r, err := Open(t.Context(), dir, c, &registry, out)
	if err != nil {
		t.Fatal(err)
	}
	canary := strings.Repeat("A", 43)
	req := message(1, "test.redact")
	req.Data = json.RawMessage(`{"name":"test.redact","timeout_s":10,"args":{"literal":"wta_` + canary + `","escaped":"w\u0074a_` + canary + `"}}`)
	r.Handle(req)
	_ = next(t, out)
	raw, err := os.ReadFile(filepath.Join(dir, "journal", req.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	frame := next(t, out)
	for _, data := range []struct {
		field string
		raw   json.RawMessage
	}{{"args", raw}, {"result", frame.Data}} {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(data.raw, &object); err != nil {
			t.Fatal(err)
		}
		var values map[string]string
		if err := json.Unmarshal(object[data.field], &values); err != nil || values["literal"] != "wta_***" || values["escaped"] != "wta_***" {
			t.Errorf("%s did not redact both credential spellings", data.field)
		}
	}
}
