package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

func echo(t *testing.T) *Registry {
	t.Helper()
	registry := &Registry{}
	run := func(_ context.Context, args json.RawMessage, _ func(any)) (any, error) { return args, nil }
	for name, spec := range map[string]Spec{
		"test.echo": {Recovery: Rerun, Run: run}, "test.queued": {Recovery: Rerun, Queue: "test", Run: run},
	} {
		if err := registry.Register(name, spec); err != nil {
			t.Fatal(err)
		}
	}
	return registry
}

func journaled(t *testing.T, dir string, i int, content string) string {
	t.Helper()
	path := filepath.Join(dir, "journal", fmt.Sprintf("%026d.json", i))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func result(t *testing.T, out recorder) (string, proto.CommandResult) {
	t.Helper()
	for {
		e := next(t, out)
		if e.Type != "command_result" {
			continue
		}
		var body proto.CommandResult
		if err := json.Unmarshal(e.Data, &body); err != nil {
			t.Fatal(err)
		}
		return *e.Re, body
	}
}

func TestS1_AGT_10_DamagedJournalFileDoesNotStopTheAgent(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 16)}
	dir := t.TempDir()
	journaled(t, dir, 1, "")
	journaled(t, dir, 2, `{"id":"other","state":"started"}`)
	// A started entry without its arguments cannot run again: it ends as interrupted.
	journaled(t, dir, 3, fmt.Sprintf(`{"id":"%026d","name":"test.echo","state":"started"}`, 3))
	r := open(t, dir, c, echo(t), out)
	id, body := result(t, out)
	if id != fmt.Sprintf("%026d", 3) || body.OK || body.Error.Message != "interrupted by agent restart" {
		t.Fatalf("recovered %s: %+v", id, body)
	}
	if aside, err := filepath.Glob(filepath.Join(dir, "journal", "*.bad")); err != nil || len(aside) != 2 {
		t.Fatalf("set aside: %v, %v", aside, err)
	}
	r.Handle(message(1, "test.echo"))
	if id, body := result(t, out); id != fmt.Sprintf("%026d", 1) || !body.OK {
		t.Fatalf("command after the damage %s: %+v", id, body)
	}
}

func TestS1_AGT_11_FailedWriteAtStartDoesNotStopTheAgent(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := &flakySpool{recorder: recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 8)}}
	dir := t.TempDir()
	frame, err := out.New("command_result", nil, proto.CommandResult{Name: "test.echo", OK: true, Result: json.RawMessage("{}")})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(entry{ID: fmt.Sprintf("%026d", 1), Name: "test.echo", State: "started", Result: &frame})
	if err != nil {
		t.Fatal(err)
	}
	journaled(t, dir, 1, string(raw))
	out.failures.Store(2) // at the start and at the first background try
	r := open(t, dir, c, echo(t), out)
	for deadline := time.Now().Add(30 * time.Second); c.WaitersIn(100*time.Millisecond) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the failed spool write is not retried")
		}
	}
	c.Advance(100 * time.Millisecond)
	if got := next(t, out.recorder); got.ID != frame.ID {
		t.Fatalf("published %s, want the journaled result %s", got.ID, frame.ID)
	}
	waitJournalDone(t, r, 1)
}

func TestS1_AGT_9_UnwritableJournalIsAnswered(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 16)}
	dir := t.TempDir()
	r := open(t, dir, c, echo(t), out)
	journal := filepath.Join(dir, "journal")
	if err := os.RemoveAll(journal); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"test.echo", "test.queued"} {
		r.Handle(message(i, name))
		if id, body := result(t, out); id != fmt.Sprintf("%026d", i) || body.OK || body.Error.Code != proto.CodeInternal {
			t.Fatalf("%s: %s %+v", name, id, body)
		}
	}
	r.Handle(message(2, "test.unknown"))
	if id, body := result(t, out); id != fmt.Sprintf("%026d", 2) || body.OK || body.Error.Code != proto.CodeUnknownCommand {
		t.Fatalf("unknown command: %s %+v", id, body)
	}
	if err := os.Mkdir(journal, 0o700); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"test.echo", "test.queued"} {
		r.Handle(message(i, name))
		if _, body := result(t, out); !body.OK {
			t.Fatalf("%s after the disk recovered: %+v", name, body)
		}
	}
}

func TestS1_AGT_10_RejectedCommandIsPublishedAfterAFailedSpoolWrite(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := &flakySpool{recorder: recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 8)}}
	r := open(t, t.TempDir(), c, echo(t), out)
	out.failures.Store(1)
	r.Handle(message(1, "test.unknown"))
	if id, body := result(t, out.recorder); id != fmt.Sprintf("%026d", 1) || body.Error.Code != proto.CodeUnknownCommand {
		t.Fatalf("%s: %+v", id, body)
	}
	waitJournalDone(t, r, 1)
}

func TestS1_AGT_10_FailedJournalCleanupDoesNotStopACommand(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 16)}
	dir := t.TempDir()
	r := open(t, dir, c, echo(t), out)
	frame, err := out.New("command_result", nil, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	for i := range journalLimit {
		id := fmt.Sprintf("%026d", i+1000)
		r.entries[id] = &entry{ID: id, State: "done", Result: &frame, Sequence: uint64(i)}
	}
	r.sequence = journalLimit
	r.mu.Unlock()
	// The oldest file cannot be removed: a folder with something in it has its name.
	if err := os.MkdirAll(filepath.Join(dir, "journal", fmt.Sprintf("%026d.json", 1000), "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.Handle(message(1, "test.echo"))
	if id, body := result(t, out); id != fmt.Sprintf("%026d", 1) || !body.OK {
		t.Fatalf("%s: %+v", id, body)
	}
}
