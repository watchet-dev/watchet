package sites

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

func TestS2_RUN_2_ConfirmRetryEligibility(t *testing.T) {
	t.Parallel()
	for _, item := range []struct {
		trigger schedule.Trigger
		out     resultOutcome
		want    bool
	}{
		{schedule.Scheduled, resultOutcome{disposition: applied, status: unknown}, true},
		{schedule.Scheduled, resultOutcome{disposition: applied, status: degraded}, true},
		{schedule.Scheduled, resultOutcome{disposition: applied, status: down}, false},
		{schedule.Scheduled, resultOutcome{disposition: storedUncounted, status: up}, false},
		{schedule.Scheduled, resultOutcome{disposition: applied, status: up, check: Check{OK: true}}, false},
		{schedule.CheckNow, resultOutcome{disposition: applied, status: up}, false},
		{schedule.Retry, resultOutcome{disposition: applied, status: up}, false},
	} {
		if got := needsRetry(item.trigger, item.out); got != item.want {
			t.Errorf("retry for %+v = %v", item, got)
		}
	}
}

func TestS2_RUN_3_ConfirmShareAndCancellation(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(3600, 0))
	var callCount atomic.Int64
	entered := make(chan struct{}, 2)
	allow := make(chan struct{})
	group := confirmation{clock: c, confirm: func(ctx context.Context) bool {
		callCount.Add(1)
		entered <- struct{}{}
		select {
		case <-allow:
			return true
		case <-ctx.Done():
			return false
		}
	}}
	result := make(chan bool, 1)
	go func() { result <- group.online(t.Context()) }()
	<-entered
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if group.online(cancelled) || !errors.Is(cancelled.Err(), context.Canceled) {
		t.Fatal("cancelled waiter was counted as online")
	}
	close(allow)
	if !<-result || callCount.Load() != 1 {
		t.Fatal("in-flight probe did not supply the shared answer")
	}
}

func TestS2_HLT_1_CheckHealth(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(3600, 0))
	s := Service{clock: c, lastScheduled: c.Now(), scopes: map[schedule.Key]checkScope{
		"site:s": {interval: 2 * time.Minute},
	}}
	c.Advance(4 * time.Minute)
	if err := s.checkHealth(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.Advance(time.Millisecond)
	if err := s.checkHealth(t.Context()); err == nil {
		t.Fatal("no recent scheduled completion")
	}
	delete(s.scopes, "site:s")
	if err := s.checkHealth(t.Context()); err != nil {
		t.Fatal(err)
	}
}
