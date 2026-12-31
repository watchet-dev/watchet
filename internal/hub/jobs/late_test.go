package jobs

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

type lateFixture struct {
	*testing.T
	clock  *clock.Fake
	runner *Runner
}

func newLateFixture(t *testing.T, job Job) *lateFixture {
	t.Helper()
	f := &lateFixture{T: t, clock: clock.NewFake(time.Unix(0, 0))}
	f.runner = NewRunner(f.clock, nil)
	job.Name, job.Schedule = "sample", Every(24*time.Hour)
	if err := f.runner.Register(job); err != nil {
		t.Fatal(err)
	}
	f.runner.Start(t.Context())
	return f
}

func (f *lateFixture) want(step string, from time.Time, late []Late, undecided ...string) {
	f.Helper()
	gotLate, gotUndecided := f.runner.Late(from)
	if !slices.Equal(gotLate, late) || !slices.Equal(gotUndecided, undecided) {
		f.Fatalf("%s: late %v, undecided %v, want %v, %v", step, gotLate, gotUndecided, late, undecided)
	}
}

func TestS0_JOB_8_FailingJobIsLate(t *testing.T) {
	t.Parallel()
	failure := errors.New("refused")
	f := newLateFixture(t, Job{Timeout: time.Minute, Run: func(context.Context) error { return failure }})
	run := func() {
		t.Helper()
		if err := f.runner.RunNow(t.Context(), "sample"); !errors.Is(err, failure) {
			t.Fatal(err)
		}
	}
	never := time.Time{}
	f.want("no run yet", never, nil, "sample")
	run()
	f.clock.Advance(time.Hour)
	run()
	f.want("two failures in an hour", never, nil, "sample")
	run()
	f.want("three failures", never, []Late{{Name: "sample", Err: "refused"}})
	known := f.clock.Now().Add(time.Second)
	f.clock.Advance(time.Hour)
	f.want("no run since the known cause was over", known, nil, "sample")
	failure = nil
	run()
	f.want("a run succeeded", never, nil)
	failure = errors.New("refused")
	for range 5 {
		run()
	}
	f.want("many failures at once", never, nil, "sample")
}

func TestS0_JOB_8_RunThatDoesNotEndIsLate(t *testing.T) {
	t.Parallel()
	started, release := make(chan struct{}), make(chan struct{})
	f := newLateFixture(t, Job{Timeout: time.Minute, OwnAlert: true, Run: func(context.Context) error {
		close(started)
		<-release
		return nil
	}})
	done := make(chan error, 1)
	go func() { done <- f.runner.RunNow(t.Context(), "sample") }()
	<-started
	f.want("within its limit", time.Time{}, nil, "sample")
	f.clock.Advance(time.Hour)
	waitFor(t, func() bool {
		f.runner.mu.Lock()
		defer f.runner.mu.Unlock()
		return !f.runner.byName["sample"].expired.IsZero()
	})
	f.want("the limit just passed", time.Time{}, nil, "sample")
	f.clock.Advance(5 * time.Minute)
	f.want("it does not end", time.Time{}, []Late{{Name: "sample"}})
	close(release)
	if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	f.want("it ended, and its failure is told elsewhere", time.Time{}, nil)
}
