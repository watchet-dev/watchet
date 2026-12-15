package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS1_AGT_10_S1_AGT_11_RecoverJournal(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 32)}
	dir := t.TempDir()
	journal := Runner{dir: filepath.Join(dir, "journal"), entries: make(map[string]*entry)}
	if err := journal.readJournal(); err != nil {
		t.Fatal(err)
	}
	var registry Registry
	var calls atomic.Int32
	run := func(_ context.Context, args json.RawMessage, _ func(any)) (any, error) {
		calls.Add(1)
		if string(args) != "{\"keep\":true}" {
			return nil, errors.New("recovery lost arguments")
		}
		return struct{}{}, nil
	}
	if err := registry.Register("test.rerun", Spec{Run: run, Recovery: Rerun}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("test.fail", Spec{Run: run, Recovery: Fail}); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"test.rerun", "test.fail", "test.rerun"} {
		e := entry{ID: fmt.Sprintf("%026d", i), Name: name, State: "started", Args: json.RawMessage("{\"keep\":true}"), TimeoutS: 10, Sequence: uint64(i)}
		if i == 2 {
			result, err := out.New("command_result", &e.ID, proto.CommandResult{Name: name, OK: true})
			if err != nil {
				t.Fatal(err)
			}
			e.Result = &result
		}
		if err := journal.save(&e); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Open(t.Context(), dir, c, &registry, out)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]proto.Envelope)
	for range 4 {
		e := next(t, out)
		if e.Type == "command_result" {
			seen[*e.Re] = e
		}
	}
	assertCode(t, seen[fmt.Sprintf("%026d", 1)], proto.CodeInternal)
	if calls.Load() != 1 || seen[fmt.Sprintf("%026d", 2)].ID != journal.entries[fmt.Sprintf("%026d", 2)].Result.ID {
		t.Fatal("finished command reran")
	}
	waitIdle(t, r)
}

// waitIdle waits until every launched command has released its slot. A command journals its "done" state after
// publishing the result and frees the slot only then, so the test's temporary directory is not removed under that
// write.
func waitIdle(t *testing.T, r *Runner) {
	t.Helper()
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
			t.Fatal("commands still running")
		}
		_ = wall.Sleep(t.Context(), time.Millisecond)
	}
}

func TestS1_AGT_10_JournalKeepsNewest(t *testing.T) {
	r := Runner{dir: t.TempDir(), entries: make(map[string]*entry)}
	for i := range 260 {
		id := fmt.Sprintf("%026d", i)
		result := proto.Envelope{ID: id}
		if err := r.save(&entry{ID: id, Name: "test.once", State: "done", Result: &result, Sequence: uint64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	r.entries = make(map[string]*entry)
	if err := r.readJournal(); err != nil {
		t.Fatal(err)
	}
	if len(r.entries) != 256 || r.entries[fmt.Sprintf("%026d", 3)] != nil || r.entries[fmt.Sprintf("%026d", 4)] == nil {
		t.Fatal("wrong retained journal")
	}
}

func TestS1_AGT_11_RecoverOverCapacityJournal(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 32)}
	dir := t.TempDir()
	journal := Runner{dir: filepath.Join(dir, "journal"), entries: make(map[string]*entry)}
	if err := journal.readJournal(); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		e := entry{
			ID: fmt.Sprintf("%026d", i), Name: "test.rerun", State: "started",
			Args: json.RawMessage(fmt.Sprintf(`{"index":%d}`, i)), TimeoutS: 10, Sequence: uint64(i),
		}
		if err := journal.save(&e); err != nil {
			t.Fatal(err)
		}
	}
	var registry Registry
	var calls atomic.Int32
	if err := registry.Register("test.rerun", Spec{Recovery: Rerun, Run: func(_ context.Context, args json.RawMessage, _ func(any)) (any, error) {
		calls.Add(1)
		return args, nil
	}}); err != nil {
		t.Fatal(err)
	}
	r, err := Open(t.Context(), dir, c, &registry, out)
	if err != nil {
		t.Fatal(err)
	}
	results := make(map[string]string)
	for len(results) < 5 {
		e := next(t, out)
		if e.Type != "command_result" {
			continue
		}
		if results[*e.Re] != "" {
			t.Fatal("command completed twice")
		}
		results[*e.Re] = e.ID
		var result proto.CommandResult
		if err := json.Unmarshal(e.Data, &result); err != nil {
			t.Fatal(err)
		}
		if *e.Re == fmt.Sprintf("%026d", 4) {
			assertCode(t, e, proto.CodeInternal)
			if result.Error.Message != "interrupted by agent restart" {
				t.Fatal(result.Error.Message)
			}
		} else if !result.OK {
			t.Fatal("command did not rerun")
		}
	}
	for i := range 5 {
		req := message(i, "test.rerun")
		r.Handle(req)
		got := next(t, out)
		if got.Type != "command_result" || got.ID != results[req.ID] {
			t.Fatal("command replay changed the stored result")
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("executed %d commands, want 4", calls.Load())
	}
}

func TestS1_AGT_9_S1_AGT_12_ProgressAndErrors(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 16)}
	var registry Registry
	progressFn := make(chan func(any), 1)
	failure := make(chan error)
	if err := registry.Register("test.progress", Spec{Recovery: Rerun, Run: func(ctx context.Context, _ json.RawMessage, progress func(any)) (any, error) {
		progressFn <- progress
		select {
		case err := <-failure:
			return nil, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}); err != nil {
		t.Fatal(err)
	}
	r, err := Open(t.Context(), t.TempDir(), c, &registry, out)
	if err != nil {
		t.Fatal(err)
	}
	r.Handle(message(1, "test.progress"))
	_ = next(t, out)
	progress := <-progressFn
	progress(map[string]int{"n": 1})
	if e := next(t, out); e.Type != "command_progress" || string(e.Data) != "{\"n\":1}" {
		t.Fatal(e)
	}
	progress(map[string]int{"n": 2})
	progress(map[string]int{"n": 3})
	wall := clock.Real()
	limit := wall.Now().Add(time.Second)
	for c.WaitersIn(5*time.Second) == 0 && wall.Now().Before(limit) {
		_ = wall.Sleep(t.Context(), time.Millisecond)
	}
	if c.WaitersIn(5*time.Second) == 0 {
		t.Fatal("progress timer missing")
	}
	c.Advance(5 * time.Second)
	if e := next(t, out); e.Type != "command_progress" || string(e.Data) != "{\"n\":3}" {
		t.Fatal(e)
	}
	failure <- BadArgs("invalid")
	assertCode(t, next(t, out), proto.CodeBadArgs)
	r.Handle(message(2, "test.progress"))
	_ = next(t, out)
	<-progressFn
	failure <- errors.New("failure")
	assertCode(t, next(t, out), proto.CodeInternal)
}
