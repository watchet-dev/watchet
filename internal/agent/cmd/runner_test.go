package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

// open opens a runner and, when the test ends, waits until every launched command has released its slot. A
// command journals its "done" state after publishing the result and frees the slot only then, so the cleanup that
// removes the test's temporary directory (registered earlier, run later) never races that write.
func open(t *testing.T, dir string, c clock.Clock, registry *Registry, out Output) *Runner {
	t.Helper()
	r, err := Open(t.Context(), dir, c, registry, out)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		wall := clock.Real()
		limit := wall.Now().Add(3 * time.Second)
		for {
			r.mu.Lock()
			idle := len(r.slots) == 0
			r.mu.Unlock()
			if idle {
				return
			}
			if !wall.Now().Before(limit) {
				t.Error("commands still running after the test")
				return
			}
			// t.Context() is already cancelled here.
			_ = wall.Sleep(context.Background(), time.Millisecond)
		}
	})
	return r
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
	r := open(t, t.TempDir(), c, &registry, out)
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
	r := open(t, dir, c, &registry, out)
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

func TestS1_AGT_11_RetryFailedJournalWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 8)}
	release := make(chan struct{})
	runs := 0
	var registry Registry
	if err := registry.Register("test.once", Spec{Recovery: Fail, Run: func(context.Context, json.RawMessage, func(any)) (any, error) {
		runs++
		<-release
		return map[string]int{"n": 1}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r := open(t, dir, c, &registry, out)
	journal := filepath.Join(dir, "journal")
	r.Handle(message(1, "test.once"))
	if got := next(t, out); got.Type != "command_ack" {
		t.Fatal(got.Type)
	}
	if err := os.Chmod(journal, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(journal, 0o700) })
	close(release)
	deadline := time.Now().Add(3 * time.Second)
	for c.WaitersIn(100*time.Millisecond) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the failed journal write is not retried")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.Handle(message(1, "test.once"))
	if got := next(t, out); got.Type != "command_ack" {
		t.Fatalf("redelivery during the retry: %s, want command_ack", got.Type)
	}
	if err := os.Chmod(journal, 0o700); err != nil {
		t.Fatal(err)
	}
	c.Advance(100 * time.Millisecond)
	if got := next(t, out); got.Type != "command_result" {
		t.Fatalf("after the retry: %s, want command_result", got.Type)
	}
	if runs != 1 {
		t.Fatalf("handler ran %d times, want 1", runs)
	}
	// The slot is released just after the result is sent, outside the lock.
	deadline = time.Now().Add(3 * time.Second)
	for {
		r.mu.Lock()
		running, slots := len(r.running), len(r.slots)
		r.mu.Unlock()
		if running == 0 && slots == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("running %d, slots %d after the result was journaled", running, slots)
		}
		time.Sleep(time.Millisecond)
	}
}

// flakySpool fails the first spool writes, then records like recorder.
type flakySpool struct {
	recorder
	failures atomic.Int32
}

func (f *flakySpool) Durable(ctx context.Context, e proto.Envelope) error {
	if f.failures.Add(-1) >= 0 {
		return errors.New("spool write failed")
	}
	return f.recorder.Durable(ctx, e)
}

func TestS1_AGT_10_RetryFailedSpoolWrite(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := &flakySpool{recorder: recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 8)}}
	out.failures.Store(1)
	var runs atomic.Int32
	var registry Registry
	if err := registry.Register("test.once", Spec{Recovery: Fail, Run: func(context.Context, json.RawMessage, func(any)) (any, error) {
		runs.Add(1)
		return map[string]int{"n": 1}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	r := open(t, t.TempDir(), c, &registry, out)
	r.Handle(message(1, "test.once"))
	if got := next(t, out.recorder); got.Type != "command_ack" {
		t.Fatal(got.Type)
	}
	deadline := time.Now().Add(3 * time.Second)
	for c.WaitersIn(100*time.Millisecond) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the failed spool write is not retried")
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.Advance(100 * time.Millisecond)
	if got := next(t, out.recorder); got.Type != "command_result" {
		t.Fatalf("after the retry: %s, want command_result", got.Type)
	}
	if runs.Load() != 1 {
		t.Fatalf("handler ran %d times, want 1", runs.Load())
	}
	// The slot is released just after the result is spooled, outside the lock the spool write held.
	deadline = time.Now().Add(3 * time.Second)
	for {
		r.mu.Lock()
		e, running, slots := r.entries[message(1, "test.once").ID], len(r.running), len(r.slots)
		r.mu.Unlock()
		if e != nil && e.State == "done" && running == 0 && slots == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("entry %+v, running %d, slots %d after the result was spooled", e, running, slots)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestS7_UPD_4_RedeliveredUpdate(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 16)}
	var calls atomic.Int32
	var registry Registry
	if err := registry.Register("agent.update", Spec{Queue: "update", Recovery: Rerun, Run: func(context.Context, json.RawMessage, func(any)) (any, error) {
		calls.Add(1)
		return map[string]string{"version": "2.0.0"}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	r := open(t, t.TempDir(), c, &registry, out)
	frame := message(1, "agent.update")
	frame.Data = json.RawMessage(`{"name":"agent.update","args":{"version":"2.0.0"},"timeout_s":300}`)
	r.Handle(frame)
	if got := next(t, out); got.Type != "command_ack" {
		t.Fatal(got.Type)
	}
	result := next(t, out)
	r.Handle(frame)
	replay := next(t, out)
	if calls.Load() != 1 || result.Type != "command_result" || replay.ID != result.ID || replay.Re == nil || *replay.Re != frame.ID {
		t.Fatal("redelivery repeated the operation or changed IDs")
	}
}
