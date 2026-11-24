package clock

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Fake is a manually advanced clock. It is safe for concurrent use.
type Fake struct {
	mu           sync.Mutex
	now          time.Time
	nextSequence uint64
	waiting      map[*fakeTimer]struct{}
}

// NewFake starts a clock at start, normalized to UTC.
func NewFake(start time.Time) *Fake {
	return &Fake{now: start.UTC(), waiting: make(map[*fakeTimer]struct{})}
}

// Now returns the current fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Waiters returns the number of currently scheduled timers, tickers and sleeps.
func (f *Fake) Waiters() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.waiting)
}

// WaitersIn returns the number of scheduled timers, tickers and sleeps due exactly d from now.
func (f *Fake) WaitersIn(d time.Duration) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for timer := range f.waiting {
		if timer.deadline.Equal(f.now.Add(d)) {
			n++
		}
	}
	return n
}

// Advance moves time forward and triggers due work.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.set(f.now.Add(d))
}

// Set advances the clock to t. It panics when t is before the current time.
func (f *Fake) Set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.set(t.UTC())
}

func (f *Fake) set(target time.Time) {
	if target.Before(f.now) {
		panic("clock: cannot move fake clock backwards")
	}
	var due []*fakeTimer
	for timer := range f.waiting {
		if !timer.deadline.After(target) {
			due = append(due, timer)
		}
	}
	slices.SortFunc(due, func(a, b *fakeTimer) int {
		if order := a.deadline.Compare(b.deadline); order != 0 {
			return order
		}
		if a.sequence < b.sequence {
			return -1
		}
		return 1
	})
	for _, timer := range due {
		deadline := timer.deadline
		select {
		case timer.ch <- deadline:
		default:
		}
		if timer.period == 0 {
			delete(f.waiting, timer)
			continue
		}
		timer.deadline = target.Add(timer.period - target.Sub(deadline)%timer.period)
	}
	f.now = target
}

// NewTimer schedules a one-shot timer.
func (f *Fake) NewTimer(d time.Duration) Timer {
	timer := &fakeTimer{clock: f, ch: make(chan time.Time, 1)}
	timer.Reset(d)
	return timer
}

// NewTicker schedules periodic ticks.
func (f *Fake) NewTicker(d time.Duration) Ticker {
	ticker := &fakeTicker{timer: &fakeTimer{clock: f, ch: make(chan time.Time, 1)}}
	ticker.Reset(d)
	return ticker
}

// Sleep waits for the fake clock or for cancellation.
func (f *Fake) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := f.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C():
		return nil
	}
}

type fakeTimer struct {
	clock    *Fake
	ch       chan time.Time
	deadline time.Time
	period   time.Duration
	sequence uint64
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	return t.unschedule()
}

func (t *fakeTimer) Reset(d time.Duration) bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	active := t.unschedule()
	t.schedule(d)
	return active
}

func (t *fakeTimer) unschedule() bool {
	_, active := t.clock.waiting[t]
	delete(t.clock.waiting, t)
	select {
	case <-t.ch:
		return true
	default:
		return active
	}
}

func (t *fakeTimer) schedule(d time.Duration) {
	f := t.clock
	if d <= 0 {
		t.ch <- f.now
		return
	}
	t.deadline = f.now.Add(d)
	t.sequence = f.nextSequence
	f.nextSequence++
	f.waiting[t] = struct{}{}
}

type fakeTicker struct{ timer *fakeTimer }

func (t *fakeTicker) C() <-chan time.Time { return t.timer.C() }
func (t *fakeTicker) Stop()               { t.timer.Stop() }

func (t *fakeTicker) Reset(d time.Duration) {
	if d <= 0 {
		panic("clock: non-positive ticker period")
	}
	timer := t.timer
	timer.clock.mu.Lock()
	defer timer.clock.mu.Unlock()
	timer.unschedule()
	timer.period = d
	timer.schedule(d)
}
