// Package schedule dispatches periodic work and joins requests for the same key.
package schedule

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// Key identifies a single check target.
type Key string

// Trigger records how a run was requested.
type Trigger int

const (
	Scheduled Trigger = iota
	Retry
	CheckNow
)

const startSpacing = 25 * time.Millisecond

var (
	ErrStopped = errors.New("check scheduler stopped")
	ErrRemoved = errors.New("check schedule removed")
)

// Item is the periodic schedule and committed revision of a target. Owner is the workspace whose share of the
// workers its runs use.
type Item struct {
	Key       Key
	Rev       int64
	Owner     string
	Interval  time.Duration
	First     time.Time
	Immediate bool
}

// Outcome reports the trigger and committed value of the run that was joined.
type Outcome struct {
	Trigger Trigger
	Value   any
}

// RunFunc performs one check. Token reads the optional value from After.
type RunFunc func(ctx context.Context, key Key, trigger Trigger) (any, error)

type tokenKey struct{}

// Token returns the metadata supplied when a one-off run was scheduled.
func Token(ctx context.Context) any { return ctx.Value(tokenKey{}) }

type result struct {
	outcome Outcome
	err     error
}

type control struct {
	apply func(*runQueue)
	done  chan struct{}
}

type task struct {
	key            Key
	owner          string
	trigger        Trigger
	plan           *planning
	at             time.Time
	asap           bool
	token          any
	waiters        []chan result
	draft          func(context.Context)
	request, queue context.Context
	begin          chan struct{}
	started        bool
	rev            int64 // the key's revision when the run started
	// next and late are the due plan and the check-now callers that wait for a run of an older revision to end.
	next *planning
	late []chan result
}

type event struct {
	task     *task
	accepted chan struct{}
	started  time.Time
	result   result
}

// Scheduler owns one planning loop and a fixed worker pool.
type Scheduler struct {
	clock    clock.Clock
	workers  int
	run      RunFunc
	rnd      func(int64) int64
	control  chan control
	done     chan struct{}
	jobs     chan *task
	events   chan event
	once     sync.Once
	cancel   context.CancelFunc
	inFlight atomic.Int64
	drift    driftRing
}

// New constructs a scheduler. The caller starts it before submitting work.
func New(c clock.Clock, workers int, run RunFunc, rnd func(int64) int64) *Scheduler {
	return &Scheduler{
		clock: c, workers: workers, run: run, rnd: rnd, control: make(chan control),
		done: make(chan struct{}), jobs: make(chan *task), events: make(chan event, workers*2),
	}
}

// Start launches the planner and workers.
func (s *Scheduler) Start(ctx context.Context) {
	s.once.Do(func() {
		runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		s.cancel = cancel
		for range s.workers {
			go s.worker(runCtx)
		}
		go s.loop(runCtx)
	})
}

// Upsert schedules a periodic check if its revision is current.
func (s *Scheduler) Upsert(it Item) {
	_ = s.send(context.Background(), func(q *runQueue) { q.upsert(it) })
}

// Remove retires a schedule revision. A running check can finish.
func (s *Scheduler) Remove(key Key, rev int64) {
	_ = s.send(context.Background(), func(q *runQueue) { q.remove(key, rev) })
}

// Apply sets or removes a committed plan. A plan without an interval is retired.
func (s *Scheduler) Apply(ctx context.Context, it Item) {
	_ = s.send(ctx, func(q *runQueue) {
		if it.Interval > 0 {
			q.upsert(it)
		} else {
			q.remove(it.Key, it.Rev)
		}
	})
}

// After schedules a one-off run with optional run metadata.
func (s *Scheduler) After(key Key, delay time.Duration, trigger Trigger, token any) {
	_ = s.send(context.Background(), func(q *runQueue) { q.after(key, delay, trigger, token) })
}

// RunNow requests or joins a run of the owner's key. Cancelling a waiter leaves the shared run active.
func (s *Scheduler) RunNow(ctx context.Context, owner string, key Key) (Outcome, error) {
	done := make(chan result, 1)
	if err := s.send(ctx, func(q *runQueue) { q.runNow(owner, key, done) }); err != nil {
		return Outcome{}, err
	}
	select {
	case res := <-done:
		return res.outcome, res.err
	case <-ctx.Done():
		return Outcome{}, ctx.Err()
	}
}

// Do runs a draft of the owner on the pool. A draft has five seconds to acquire a slot.
func (s *Scheduler) Do(ctx context.Context, owner string, f func(context.Context)) error {
	queueCtx, cancel := clock.WithTimeout(ctx, s.clock, 5*time.Second)
	defer cancel()
	done := make(chan result, 1)
	t := &task{owner: owner, draft: f, request: ctx, queue: queueCtx, begin: make(chan struct{}), waiters: []chan result{done}}
	if err := s.send(queueCtx, func(q *runQueue) { q.enqueueDraft(t) }); err != nil {
		return err
	}
	select {
	case <-t.begin:
	case res := <-done:
		return res.err
	case <-queueCtx.Done():
		select {
		case <-t.begin:
		default:
			return queueCtx.Err()
		}
	}
	cancel()
	select {
	case res := <-done:
		return res.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Scheduler) send(ctx context.Context, apply func(*runQueue)) error {
	message := control{apply: apply, done: make(chan struct{})}
	select {
	case s.control <- message:
	case <-s.done:
		return ErrStopped
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-message.done:
		return nil
	case <-s.done:
		return ErrStopped
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Stop stops dispatching immediately and cancels running checks two seconds before the deadline.
func (s *Scheduler) Stop(ctx context.Context) error {
	s.Start(ctx)
	if err := s.send(ctx, func(q *runQueue) { q.beginStop() }); err != nil && !errors.Is(err, ErrStopped) {
		s.cancel()
		return err
	}
	var abort <-chan time.Time
	if deadline, ok := ctx.Deadline(); ok {
		timer := s.clock.NewTimer(max(0, deadline.Sub(s.clock.Now())-2*time.Second))
		defer timer.Stop()
		abort = timer.C()
	}
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		s.cancel()
		return ctx.Err()
	case <-abort:
		s.cancel()
	}
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// InFlight reports checks and drafts currently running.
func (s *Scheduler) InFlight() int64 { return s.inFlight.Load() }

// Drift returns recent scheduled start delays, in chronological order.
func (s *Scheduler) Drift() []time.Duration { return s.drift.recent(s.clock.Now()) }

func (s *Scheduler) loop(ctx context.Context) {
	q := newRunQueue(s)
	defer close(s.done)
	defer close(s.jobs)
	defer s.cancel()
	timer := s.clock.NewTimer(time.Hour)
	defer timer.Stop()
	cancelled := ctx.Done()
	for {
		if q.stopping && q.running == 0 {
			return
		}
		now := s.clock.Now()
		q.promote(now)
		q.dispatch(now)
		var wake <-chan time.Time
		if at := q.nextWake(); !at.IsZero() {
			timer.Reset(max(0, at.Sub(s.clock.Now())))
			if !s.clock.Now().Before(at) {
				continue
			}
			wake = timer.C()
		}
		select {
		case cmd := <-s.control:
			cmd.apply(q)
			close(cmd.done)
		case ev := <-s.events:
			q.observe(ev)
		case <-cancelled:
			q.beginStop()
			cancelled = nil
		case <-wake:
		}
	}
}

func (s *Scheduler) worker(ctx context.Context) {
	for t := range s.jobs {
		now := s.clock.Now()
		// An immediate first run waits in the queue behind other new work; it has no cadence to drift from.
		if t.trigger == Scheduled && t.plan != nil && !t.asap {
			s.drift.add(now, now.Sub(t.at))
		}
		accepted := make(chan struct{})
		s.events <- event{task: t, accepted: accepted, started: now}
		<-accepted
		outcome := result{outcome: Outcome{Trigger: t.trigger}}
		if t.draft != nil {
			outcome.err = runDraft(ctx, t.request, t.draft)
		} else {
			runCtx := ctx
			if t.token != nil {
				runCtx = context.WithValue(ctx, tokenKey{}, t.token)
			}
			outcome.outcome.Value, outcome.err = s.run(runCtx, t.key, t.trigger)
		}
		s.events <- event{task: t, result: outcome}
	}
}

func runDraft(ctx, request context.Context, f func(context.Context)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(request, cancel)
	defer stop()
	if request.Err() == nil {
		f(ctx)
	}
	return ctx.Err()
}
