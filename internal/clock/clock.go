// Package clock defines the hub's time source.
package clock

import (
	"context"
	"time"
)

// Clock provides the current time and scheduling primitives.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
	NewTicker(d time.Duration) Ticker
	Sleep(ctx context.Context, d time.Duration) error
}

// Timer sends a single time when its deadline is reached.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
	Reset(d time.Duration) bool
}

// Ticker sends times periodically and drops ticks a slow reader misses.
type Ticker interface {
	C() <-chan time.Time
	Stop()
	Reset(d time.Duration)
}
