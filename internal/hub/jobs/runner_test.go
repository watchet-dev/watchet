package jobs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition did not become true")
		}
		runtime.Gosched()
	}
}

func TestS0_JOB_1_S0_JOB_2_S0_JOB_4_ScheduleAndSkip(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(0, 0))
	r := NewRunner(f, slog.New(slog.DiscardHandler))
	block := make(chan struct{})
	release := func() {
		select {
		case <-block:
		default:
			close(block)
		}
	}
	defer release()
	if err := r.Register(Job{Name: "sample", Schedule: Every(time.Minute), Timeout: time.Hour, Run: func(ctx context.Context) error {
		select {
		case <-block:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}); err != nil {
		t.Fatal(err)
	}
	f.Advance(time.Hour)
	r.Start(t.Context())
	if status := r.Status()[0]; status.Runs != 0 || !status.NextRun.Equal(f.Now().Add(time.Minute)) {
		t.Fatalf("first next time: %+v", status)
	}
	if err := r.Register(Job{Name: "late"}); err == nil {
		t.Fatal("late registration accepted")
	}
	f.Advance(time.Minute)
	waitFor(t, func() bool { return r.Status()[0].Running })
	if err := r.RunNow(t.Context(), "sample"); !errors.Is(err, ErrRunning) {
		t.Fatalf("RunNow: %v", err)
	}
	f.Advance(time.Minute)
	waitFor(t, func() bool { return r.Status()[0].Skipped == 1 })
	release()
	waitFor(t, func() bool { return !r.Status()[0].Running })
	if err := r.Reschedule("sample", Every(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.Advance(2 * time.Minute)
	waitFor(t, func() bool { return r.Status()[0].Runs == 2 })
	if err := r.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestS0_JOB_3_S0_JOB_5_S0_LOG_3_RunFailuresAndStop(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(0, 0))
	var log bytes.Buffer
	r := NewRunner(f, slog.New(slog.NewTextHandler(&log, nil)))
	n := 0
	started := make(chan struct{}, 1)
	if err := r.Register(Job{Name: "sample", Schedule: Every(time.Hour), Timeout: time.Second, Run: func(ctx context.Context) error {
		n++
		switch n {
		case 1:
			return errors.New("failed")
		case 2:
			panic("fixture")
		default:
			if deadline, ok := ctx.Deadline(); !ok || !deadline.Equal(f.Now().Add(time.Second)) {
				return errors.New("wrong deadline")
			}
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}
	}}); err != nil {
		t.Fatal(err)
	}
	r.Start(t.Context())
	if err := r.RunNow(t.Context(), "sample"); err == nil {
		t.Fatal("failed job reported success")
	}
	if err := r.RunNow(t.Context(), "sample"); err == nil || !strings.Contains(log.String(), "stack=") || !strings.Contains(log.String(), "job=sample") {
		t.Fatal("panic was not recorded")
	}
	done := make(chan error, 1)
	go func() { done <- r.RunNow(t.Context(), "sample") }()
	<-started
	f.Advance(time.Second)
	if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	if status := r.Status()[0]; status.Failures != 3 || status.LastErr == "" {
		t.Fatalf("job status: %+v", status)
	}
	go func() { done <- r.RunNow(t.Context(), "sample") }()
	<-started
	if err := r.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("stop: %v", err)
	}
}

func TestS0_JOB_1_Cron(t *testing.T) {
	s, err := Cron("30 3 * * *", time.UTC)
	if err != nil || !s.Next(time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC)).Equal(time.Date(2026, 1, 2, 3, 30, 0, 0, time.UTC)) {
		t.Fatalf("cron: %v", err)
	}
	for _, expr := range []string{"@daily", "0 0 0 * * *", "not cron"} {
		if _, err := Cron(expr, time.UTC); err == nil {
			t.Fatal("invalid schedule accepted")
		}
	}
}
