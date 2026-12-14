package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS5_CMD_1_QueueOrderCapacityAndDeadline(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 128)}
	registry := &Registry{}
	started := make(chan string, 16)
	release := make(chan struct{})
	if err := registry.Register("test.serial", Spec{Queue: "test", Recovery: Rerun, Run: func(ctx context.Context, args json.RawMessage, _ func(any)) (any, error) {
		started <- string(args)
		select {
		case <-release:
			return struct{}{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("test.parallel", Spec{Recovery: Rerun, Run: func(ctx context.Context, _ json.RawMessage, _ func(any)) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}); err != nil {
		t.Fatal(err)
	}
	r, err := Open(t.Context(), t.TempDir(), c, registry, out)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		frame := message(i, "test.serial")
		frame.Data = json.RawMessage(fmt.Sprintf(`{"name":"test.serial","args":{"n":%d},"timeout_s":120}`, i))
		r.Handle(frame)
	}
	waitQueueStart(t, started, `{"n":0}`)
	acks, queued := 0, 0
	for i := 0; i < 22; i++ {
		e := next(t, out)
		switch e.Type {
		case "command_ack":
			acks++
		case "command_progress":
			queued++
			want := fmt.Sprintf(`{"state":"queued","position":%d}`, queued)
			if string(e.Data) != want {
				t.Fatalf("progress = %s, want %s", e.Data, want)
			}
		case "command_result":
			assertCode(t, e, proto.CodeBusy)
		default:
			t.Fatalf("unexpected event %s", e.Type)
		}
	}
	if acks != 11 || queued != 10 {
		t.Fatalf("acks=%d queued=%d", acks, queued)
	}
	for i := range 4 {
		r.Handle(message(100+i, "test.parallel"))
		e := next(t, out)
		if i == 3 {
			assertCode(t, e, proto.CodeBusy)
		} else if e.Type != "command_ack" {
			t.Fatalf("parallel slot %d: %s", i, e.Type)
		}
	}
	c.Advance(60 * time.Second)
	queued = 0
	for range 13 {
		e := next(t, out)
		if e.Type == "command_progress" {
			queued++
		} else {
			assertCode(t, e, proto.CodeTimeout)
		}
	}
	if queued != 10 {
		t.Fatalf("minute progress = %d", queued)
	}
	release <- struct{}{}
	waitQueueStart(t, started, `{"n":1}`)
	if e := next(t, out); e.Type != "command_result" || e.Re == nil || *e.Re != message(0, "test.serial").ID {
		t.Fatalf("first result: %v", e)
	}
	c.Advance(119 * time.Second)
	select {
	case value := <-started:
		t.Fatalf("second command lost its full timeout: %s", value)
	default:
	}
	c.Advance(time.Second)
	waitQueueStart(t, started, `{"n":2}`)
}

func TestS5_CMD_2_QueueRecoveryFollowsJournalSequence(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	out := recorder{Client: &conn.Client{Clock: c}, events: make(chan proto.Envelope, 32)}
	dir := t.TempDir()
	journal := Runner{dir: filepath.Join(dir, "journal"), entries: make(map[string]*entry)}
	if err := journal.readJournal(); err != nil {
		t.Fatal(err)
	}
	for i, sequence := range []int{3, 1, 2} {
		e := entry{
			ID: message(i, "test.serial").ID, Name: "test.serial", State: "started",
			Args: json.RawMessage(fmt.Sprintf(`{"n":%d}`, sequence)), TimeoutS: 10, Sequence: uint64(sequence),
		}
		if err := journal.save(&e); err != nil {
			t.Fatal(err)
		}
	}
	registry := &Registry{}
	started := make(chan string, 3)
	if err := registry.Register("test.serial", Spec{Queue: "test", Recovery: Rerun, Run: func(_ context.Context, args json.RawMessage, _ func(any)) (any, error) {
		started <- string(args)
		return struct{}{}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	r, err := Open(t.Context(), dir, c, registry, out)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		waitQueueStart(t, started, fmt.Sprintf(`{"n":%d}`, i))
	}
	// The journal is written after a command starts; the temp dir must outlive those writes.
	waitJournalDone(t, r, 3)
}

func waitJournalDone(t *testing.T, r *Runner, want int) {
	t.Helper()
	for deadline := time.Now().Add(time.Second); ; {
		r.mu.Lock()
		done := 0
		for _, e := range r.entries {
			if e.State == "done" {
				done++
			}
		}
		idle := len(r.running) == 0
		r.mu.Unlock()
		if done == want && idle {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("journal has %d of %d commands done", done, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitQueueStart(t *testing.T, started <-chan string, want string) {
	t.Helper()
	select {
	case got := <-started:
		if got != want {
			t.Fatalf("command args=%s, want %s", got, want)
		}
	case <-time.After(time.Second):
		t.Fatalf("command %s did not start", want)
	}
}
