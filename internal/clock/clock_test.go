package clock

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
)

func TestS0_CLK_1_AdvanceAndDrop(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("west", -3600))
	f := NewFake(start)
	tick := f.NewTicker(2 * time.Second)
	defer tick.Stop()
	late := f.NewTimer(3 * time.Second)
	early := f.NewTimer(time.Second)
	f.Advance(time.Second)
	assertTime(t, early.C(), start.Add(time.Second))
	assertQuiet(t, tick.C())
	assertQuiet(t, late.C())
	f.Set(start.Add(10 * time.Second))
	assertTime(t, tick.C(), start.Add(2*time.Second))
	assertQuiet(t, tick.C())
	assertTime(t, late.C(), start.Add(3*time.Second))
	f.Advance(2 * time.Second)
	assertTime(t, tick.C(), start.Add(12*time.Second))
	if f.WaitersIn(2*time.Second) != 1 || f.WaitersIn(time.Second) != 0 {
		t.Fatalf("waiters due in 1 s = %d, in 2 s = %d", f.WaitersIn(time.Second), f.WaitersIn(2*time.Second))
	}
	if f.Now().Location() != time.UTC || f.Waiters() != 1 {
		t.Fatalf("now = %v, waiters = %d", f.Now(), f.Waiters())
	}
}

func TestS0_CLK_1_ResetAndStop(t *testing.T) {
	t.Parallel()
	f := NewFake(time.Unix(0, 0))
	timer := f.NewTimer(time.Second)
	if !timer.Reset(2*time.Second) || !timer.Stop() || timer.Stop() || timer.Reset(0) {
		t.Fatal("wrong active state")
	}
	assertTime(t, timer.C(), f.Now())
	tick := f.NewTicker(time.Second)
	tick.Stop()
	tick.Reset(2 * time.Second)
	f.Advance(time.Second)
	assertQuiet(t, tick.C())
	f.Advance(time.Second)
	assertTime(t, tick.C(), f.Now())
	tick.Stop()
	f.Advance(2 * time.Second)
	assertQuiet(t, tick.C())
	defer func() {
		if recover() == nil {
			t.Error("Set accepted a time in the past")
		}
	}()
	f.Set(time.Unix(0, 0))
}

func TestS0_CLK_1_Sleep(t *testing.T) {
	t.Parallel()
	f := NewFake(time.Unix(0, 0))
	for _, cancelFirst := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- f.Sleep(ctx, time.Second) }()
		for f.Waiters() == 0 {
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			default:
				runtime.Gosched()
			}
		}
		var want error
		if cancelFirst {
			cancel()
			want = context.Canceled
		} else {
			f.Advance(time.Second)
		}
		if err := <-done; !errors.Is(err, want) {
			t.Errorf("Sleep error = %v, want %v", err, want)
		}
		cancel()
	}
	if f.Waiters() != 0 {
		t.Fatal("Sleep left a timer registered")
	}
}

func assertTime(t *testing.T, c <-chan time.Time, want time.Time) {
	t.Helper()
	select {
	case got := <-c:
		if !got.Equal(want) || got.Location() != time.UTC {
			t.Fatalf("time = %v, want %v in UTC", got, want)
		}
	default:
		t.Fatalf("missing time %v", want)
	}
}

func assertQuiet(t *testing.T, c <-chan time.Time) {
	t.Helper()
	select {
	case got := <-c:
		t.Fatalf("unexpected tick %v", got)
	default:
	}
}
