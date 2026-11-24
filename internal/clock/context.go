package clock

import (
	"context"
	"errors"
	"time"
)

type timedContext struct {
	context.Context
	deadline time.Time
}

func (t timedContext) Deadline() (time.Time, bool) { return t.deadline, true }

func (t timedContext) Err() error {
	if errors.Is(context.Cause(t.Context), context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return t.Context.Err()
}

// WithTimeout cancels a child context after a duration measured by c.
func WithTimeout(parent context.Context, c Clock, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	deadline := c.Now().Add(d)
	if bound, ok := parent.Deadline(); ok && bound.Before(deadline) {
		deadline = bound
	}
	cancelFunc := func() { cancel(context.Canceled) }
	if d <= 0 {
		cancel(context.DeadlineExceeded)
		return timedContext{ctx, deadline}, cancelFunc
	}
	timer := c.NewTimer(d)
	go func() {
		defer timer.Stop()
		select {
		case <-timer.C():
			cancel(context.DeadlineExceeded)
		case <-ctx.Done():
		}
	}()
	return timedContext{ctx, deadline}, cancelFunc
}
