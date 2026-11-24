package clock

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestS0_CLK_2_RealUTCAndMonotonic(t *testing.T) {
	previous := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = previous })
	c := Real()
	now := c.Now()
	if now.Location() != time.UTC || !strings.Contains(now.String(), " m=") {
		t.Fatal("real clock must return UTC with a monotonic reading")
	}
	fake := NewFake(now).Now()
	if fake.Location() != time.UTC || strings.Contains(fake.String(), " m=") {
		t.Fatal("fake clock must return UTC wall time")
	}
	timer := c.NewTimer(0)
	<-timer.C()
	timer.Reset(time.Hour)
	timer.Stop()
	ticker := c.NewTicker(time.Millisecond)
	_ = ticker.C()
	ticker.Reset(time.Hour)
	ticker.Stop()
	if err := c.Sleep(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
