package schedule

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

type runObservation struct {
	key     Key
	trigger Trigger
	at      time.Time
	token   any
}

func TestS2_SCH_1_S2_SCH_2_S2_SCH_4_S2_SCH_5_SpreadSpacing(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(7200, 0))
	start := c.Now()
	calls := make(chan runObservation, 32)
	s := New(c, 8, func(_ context.Context, k Key, trigger Trigger) (any, error) {
		calls <- runObservation{k, trigger, c.Now(), nil}
		return nil, nil
	}, func(n int64) int64 { return n / 2 })
	s.Start(t.Context())
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	s.Upsert(Item{Key: "spread", Rev: 1, Interval: time.Minute})
	s.Upsert(Item{Key: "restart", Rev: 1, Interval: time.Minute, First: start.Add(10 * time.Second)})
	c.Advance(10 * time.Second)
	if got := <-calls; got.key != "restart" || !got.at.Equal(start.Add(10*time.Second)) {
		t.Fatalf("restart cadence: %+v", got)
	}
	c.Advance(5 * time.Second)
	if got := <-calls; got.key != "spread" || !got.at.Equal(start.Add(15*time.Second)) {
		t.Fatalf("first spread: %+v", got)
	}
	for i := range 20 {
		s.Upsert(Item{Key: Key(fmt.Sprintf("site:%02d", i)), Rev: 1, Interval: time.Hour, Immediate: true})
	}
	var prior time.Time
	for range 20 {
		c.Advance(25 * time.Millisecond)
		got := <-calls
		if got.trigger != 0 || !prior.IsZero() && got.at.Sub(prior) < 25*time.Millisecond {
			t.Fatalf("check starts too close: %s, %s", prior, got.at)
		}
		prior = got.at
	}
	// Immediate first runs queue behind each other; only the two cadence runs are drift samples.
	if len(s.Drift()) != 2 {
		t.Fatalf("want 2 scheduled drift samples, got %d", len(s.Drift()))
	}
}

func TestS2_SCH_3_S2_SCH_8_S2_REV_3_JoinAndRemove(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(7200, 0))
	started, release := make(chan struct{}, 3), make(chan struct{})
	s := New(c, 1, func(_ context.Context, _ Key, t Trigger) (any, error) {
		started <- struct{}{}
		<-release
		return t, nil
	}, func(int64) int64 { return 0 })
	s.Start(t.Context())
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	s.Upsert(Item{Key: "site:a", Rev: 1, Interval: time.Minute, Immediate: true})
	<-started

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	answer := make(chan result, 1)
	if err := s.send(ctx, func(q *runQueue) { q.runNow("site:a", answer) }); err != nil {
		t.Fatal(err)
	}
	s.Remove("site:a", 3)
	s.Upsert(Item{Key: "site:a", Rev: 2, Interval: time.Minute, Immediate: true})
	close(release)
	got := <-answer
	if got.err != nil || got.outcome.Trigger != Scheduled || got.outcome.Value != Scheduled {
		t.Fatalf("joined run: %+v", got)
	}
	if err := s.send(ctx, func(q *runQueue) {
		if q.plans["site:a"] != nil {
			t.Error("older upsert resurrected a removed key")
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS2_SCH_2_JitterAndS2_SCH_3_SkipSlowSlot(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(7200, 0))
	calls := make(chan time.Time, 8)
	release := make(chan struct{}, 8)
	s := New(c, 2, func(ctx context.Context, _ Key, _ Trigger) (any, error) {
		calls <- c.Now()
		select {
		case <-release:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, func(n int64) int64 { return n - 1 })
	s.Start(t.Context())
	t.Cleanup(func() {
		close(release)
		_ = s.Stop(context.Background())
	})
	s.Upsert(Item{Key: "site:a", Rev: 1, Interval: time.Minute, Immediate: true})
	started := <-calls
	c.Advance(63 * time.Second)
	if err := s.send(t.Context(), func(q *runQueue) {
		q.promote(c.Now())
		if p := q.plans["site:a"]; p == nil || !p.at.Equal(started.Add(126*time.Second)) {
			t.Errorf("slow key's next slot was not skipped: %v", p)
		}
	}); err != nil {
		t.Fatal(err)
	}
	release <- struct{}{}
}

func TestS2_SCH_7_DrainThenCancel(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(7200, 0))
	started := make(chan struct{})
	s := New(c, 1, func(ctx context.Context, _ Key, _ Trigger) (any, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}, func(int64) int64 { return 0 })
	s.Start(t.Context())
	s.Upsert(Item{Key: "site:a", Rev: 1, Interval: time.Minute, Immediate: true})
	<-started
	answer := make(chan result, 1)
	if err := s.send(t.Context(), func(q *runQueue) { q.runNow("site:a", answer) }); err != nil {
		t.Fatal(err)
	}
	stopCtx, cancel := clock.WithTimeout(t.Context(), c, 9*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Stop(stopCtx) }()
	c.Advance(7 * time.Second)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := <-answer; !errors.Is(got.err, context.Canceled) {
		t.Fatalf("running check was not cancelled: %+v", got)
	}
}

func TestS2_SCH_1_AfterPreservesToken(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(7200, 0))
	calls := make(chan runObservation, 1)
	s := New(c, 1, func(ctx context.Context, key Key, trigger Trigger) (any, error) {
		calls <- runObservation{key, trigger, c.Now(), Token(ctx)}
		return nil, nil
	}, func(int64) int64 { return 0 })
	s.Start(t.Context())
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	first := c.Now().Add(time.Minute)
	s.Upsert(Item{Key: "site:a", Rev: 4, Interval: time.Minute, First: first})
	s.After("site:a", 5*time.Second, Retry, int64(4))
	c.Advance(5 * time.Second)
	if got := <-calls; got.key != "site:a" || got.trigger != Retry || got.token != int64(4) || !got.at.Equal(first.Add(-55*time.Second)) {
		t.Fatalf("retry: %+v", got)
	}
}
