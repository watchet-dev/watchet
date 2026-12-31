package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"runtime/debug"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/redact"
)

// ErrRunning indicates that the requested job is already running.
var ErrRunning = errors.New("job already running")

var validName = regexp.MustCompile(`^[a-z_]{2,32}$`)

// Job is one registered periodic operation.
type Job struct {
	Name     string
	Schedule Schedule
	Timeout  time.Duration
	Run      func(ctx context.Context) error
	// OwnAlert marks a job whose failures are told in another way: only a run that does not end makes it late.
	OwnAlert bool
}

// Status is the latest snapshot of job scheduling and execution.
type Status struct {
	Name, Schedule, LastErr                     string
	Running                                     bool
	NextRun, LastStart, LastFinish, LastSuccess time.Time
	Runs, Failures, Skipped                     uint64
}

type entry struct {
	job     Job
	status  Status
	failing time.Time           // when the first failed run in a row ended, zero after a good one
	last    [lateRuns]time.Time // when the last failed runs in a row ended, the oldest first
	expired time.Time           // when the run in progress passed its time limit
}

// Runner owns a scheduler and the lifetime of its registered jobs.
type Runner struct {
	clock    clock.Clock
	log      *slog.Logger
	mu       sync.Mutex
	entries  []*entry
	byName   map[string]*entry
	frozen   bool
	stopping <-chan struct{}
	stopped  bool
	cancel   context.CancelFunc
	done     chan struct{}
	wake     chan struct{}
	wg       sync.WaitGroup
}

// NewRunner creates an idle scheduler.
func NewRunner(c clock.Clock, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Runner{clock: c, log: log, byName: make(map[string]*entry), wake: make(chan struct{}, 1)}
}

// Register adds a unique job before the registration phase ends.
func (r *Runner) Register(j Job) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return errors.New("job registry is frozen")
	}
	if !validName.MatchString(j.Name) || j.Schedule == nil || j.Timeout <= 0 || j.Run == nil {
		return errors.New("invalid job")
	}
	if _, found := r.byName[j.Name]; found {
		return errors.New("duplicate job")
	}
	e := &entry{job: j, status: Status{Name: j.Name, Schedule: j.Schedule.String()}}
	r.byName[j.Name] = e
	r.entries = append(r.entries, e)
	return nil
}

// Freeze closes registration before modules start.
func (r *Runner) Freeze() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.frozen = true
}

// Reschedule updates the job's schedule from the current clock time.
func (r *Runner) Reschedule(name string, s Schedule) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.byName[name]
	if e == nil || s == nil {
		return errors.New("unknown job or missing schedule")
	}
	e.job.Schedule = s
	e.status.Schedule = s.String()
	if r.stopping != nil {
		e.status.NextRun = s.Next(r.clock.Now())
	}
	r.notify()
	return nil
}

// Status returns a copy of the status of every registered job.
func (r *Runner) Status() []Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	status := make([]Status, 0, len(r.entries))
	for _, e := range r.entries {
		status = append(status, e.status)
	}
	return status
}

// Start begins scheduling from the current time.
func (r *Runner) Start(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopping != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	r.cancel, r.stopping = cancel, runCtx.Done()
	r.frozen = true
	r.done = make(chan struct{})
	now := r.clock.Now()
	for _, e := range r.entries {
		e.status.NextRun = e.job.Schedule.Next(now)
	}
	go r.loop(runCtx)
}

// Stop cancels current work and waits for the scheduler and jobs to finish.
func (r *Runner) Stop(ctx context.Context) error {
	r.mu.Lock()
	done := r.done
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *Runner) notify() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Runner) loop(ctx context.Context) {
	defer func() { r.wg.Wait(); close(r.done) }()
	for ctx.Err() == nil {
		timer := r.schedule(ctx)
		var due <-chan time.Time
		if timer != nil {
			due = timer.C()
		}
		select {
		case <-ctx.Done():
		case <-r.wake:
		case <-due:
		}
		if timer != nil {
			timer.Stop()
		}
	}
	// Serialize with RunNow before waiting, so no caller can add work afterward.
	r.mu.Lock()
	r.stopped = true
	r.mu.Unlock()
}

func (r *Runner) schedule(ctx context.Context) clock.Timer {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	var next time.Time
	for _, e := range r.entries {
		at := e.status.NextRun
		if !at.IsZero() && !at.After(now) {
			if e.status.Running {
				for !at.IsZero() && !at.After(now) {
					e.status.Skipped++
					at = e.job.Schedule.Next(at)
				}
				e.status.NextRun = at
			} else {
				number := r.begin(e, now)
				go func() { _ = r.run(ctx, e, number) }()
			}
		}
		at = e.status.NextRun
		if !at.IsZero() && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	if next.IsZero() {
		return nil
	}
	timer := r.clock.NewTimer(next.Sub(r.clock.Now()))
	if !next.After(r.clock.Now()) {
		timer.Reset(0)
	}
	return timer
}

// RunNow runs one job immediately and waits for its result.
func (r *Runner) RunNow(ctx context.Context, name string) error {
	r.mu.Lock()
	e := r.byName[name]
	if e == nil || r.stopping == nil || r.stopped {
		r.mu.Unlock()
		return errors.New("unknown job or inactive runner")
	}
	if e.status.Running {
		r.mu.Unlock()
		return ErrRunning
	}
	number := r.begin(e, r.clock.Now())
	runCtx, cancel := context.WithCancel(ctx)
	stopping := r.stopping
	r.mu.Unlock()
	go func() {
		select {
		case <-stopping:
			cancel()
		case <-runCtx.Done():
		}
	}()
	defer cancel()
	r.notify()
	return r.run(runCtx, e, number)
}

func (r *Runner) begin(e *entry, now time.Time) uint64 {
	e.status.Running = true
	e.status.Runs++
	e.status.LastStart = now
	e.status.NextRun = e.job.Schedule.Next(now)
	r.wg.Add(1)
	return e.status.Runs
}

func (r *Runner) run(parent context.Context, e *entry, number uint64) (err error) {
	defer r.wg.Done()
	ctx, cancel := clock.WithTimeout(parent, r.clock, e.job.Timeout)
	defer cancel()
	defer context.AfterFunc(ctx, func() { r.expire(e, number) })()
	defer func() {
		if recover() != nil {
			r.log.ErrorContext(ctx, "job panicked", "job", e.job.Name, "stack", string(debug.Stack()))
			err = fmt.Errorf("job %s panicked", e.job.Name)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		e.status.Running = false
		e.status.LastFinish = r.clock.Now()
		e.expired = time.Time{}
		previous := e.status.LastErr
		e.status.LastErr = ""
		if err == nil {
			e.status.LastSuccess = e.status.LastFinish
			e.failing, e.last = time.Time{}, [lateRuns]time.Time{}
		} else {
			if e.failing.IsZero() {
				e.failing = e.status.LastFinish
			}
			copy(e.last[:], e.last[1:])
			e.last[lateRuns-1] = e.status.LastFinish
			e.status.LastErr = redact.String(err.Error())
			e.status.Failures++
			// A job that fails the same way at every run is logged once.
			if e.status.LastErr != previous && parent.Err() == nil {
				r.log.ErrorContext(ctx, "job failed", "job", e.job.Name, "error", e.status.LastErr)
			}
		}
	}()
	err = e.job.Run(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (r *Runner) expire(e *entry, number uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e.status.Running && e.status.Runs == number {
		e.expired = r.clock.Now()
	}
}
