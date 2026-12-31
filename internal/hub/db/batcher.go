package db

import (
	"context"
	"runtime/debug"
	"sync"
	"time"
)

// BatcherOptions configures the maximum wait, size and queue depth.
type BatcherOptions struct {
	Name              string
	FlushEvery        time.Duration
	MaxRows, QueueCap int
	Low               bool
	// Growth marks new data that is refused while free disk space is low (WriteGrowth).
	Growth bool
}

type batchRow[T any] struct {
	value    T
	done     func(error)
	queuedAt time.Time
}

// Batcher accumulates rows and writes each batch in one transaction.
type Batcher[T any] struct {
	db               *DB
	o                BatcherOptions
	write            func(*Tx, []T) error
	maxWeight        int
	weigh            func(T) int
	mu               sync.Mutex
	pending          []batchRow[T]
	started, stopped bool
	wake, done       chan struct{}
}

// NewBatcher constructs a batcher without starting a goroutine.
func NewBatcher[T any](d *DB, o BatcherOptions, write func(tx *Tx, rows []T) error) *Batcher[T] {
	if o.MaxRows <= 0 || o.QueueCap <= 0 || o.FlushEvery <= 0 {
		panic("db: invalid batcher limits")
	}
	return &Batcher[T]{db: d, o: o, write: write, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// LimitWeight ends a batch before the row that would take its weight over the limit; a row heavier than that has a
// batch of its own. It is called before Start.
func (b *Batcher[T]) LimitWeight(limit int, weigh func(T) int) { b.maxWeight, b.weigh = limit, weigh }

// Add queues a row without waiting for a transaction.
func (b *Batcher[T]) Add(row T, done func(error)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return ErrClosed
	}
	if len(b.pending) == b.o.QueueCap {
		return ErrBusy
	}
	b.pending = append(b.pending, batchRow[T]{value: row, done: done, queuedAt: b.db.clock.Now()})
	b.signal()
	return nil
}

// Start starts the batcher's worker.
func (b *Batcher[T]) Start(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.start(ctx)
}

func (b *Batcher[T]) start(ctx context.Context) {
	if !b.started {
		b.started = true
		go b.run(ctx)
	}
}

// Stop refuses new rows and waits for accepted rows to be flushed.
func (b *Batcher[T]) Stop(ctx context.Context) error {
	b.mu.Lock()
	b.stopped = true
	b.start(ctx)
	b.signal()
	b.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-b.done:
		return nil
	}
}

func (b *Batcher[T]) signal() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

func (b *Batcher[T]) run(ctx context.Context) {
	defer close(b.done)
	for {
		rows, deadline, closing := b.next(ctx)
		switch {
		case len(rows) > 0:
			b.flush(ctx, rows)
		case closing:
			return
		case deadline.IsZero():
			select {
			case <-ctx.Done():
			case <-b.wake:
			}
		default:
			timer := b.db.clock.NewTimer(deadline.Sub(b.db.clock.Now()))
			if b.db.clock.Now().Before(deadline) {
				select {
				case <-ctx.Done():
				case <-timer.C():
				case <-b.wake:
				}
			}
			timer.Stop()
		}
	}
}

func (b *Batcher[T]) next(ctx context.Context) ([]batchRow[T], time.Time, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ctx.Err() != nil {
		b.stopped = true
	}
	if len(b.pending) == 0 {
		return nil, time.Time{}, b.stopped
	}
	deadline := b.pending[0].queuedAt.Add(b.o.FlushEvery)
	if !b.stopped && len(b.pending) < b.o.MaxRows && b.db.clock.Now().Before(deadline) {
		return nil, deadline, false
	}
	n := min(len(b.pending), b.o.MaxRows)
	if b.weigh != nil {
		weight := b.weigh(b.pending[0].value)
		for i := 1; i < n; i++ {
			if weight += b.weigh(b.pending[i].value); weight > b.maxWeight {
				n = i
			}
		}
	}
	rows := make([]batchRow[T], n)
	copy(rows, b.pending[:n])
	b.pending = append(b.pending[:0], b.pending[n:]...)
	clear(b.pending[len(b.pending):cap(b.pending)])
	return rows, time.Time{}, b.stopped
}

func (b *Batcher[T]) flush(ctx context.Context, queued []batchRow[T]) {
	rows := make([]T, len(queued))
	for i, row := range queued {
		rows[i] = row.value
	}
	// Queued rows are flushed even after the worker's context ends (S0-DB-17); Write bounds each attempt.
	ctx = WithOp(context.WithoutCancel(ctx), b.o.Name)
	write := b.db.Write
	switch {
	case b.o.Growth:
		write = b.db.WriteGrowth
	case b.o.Low:
		write = b.db.WriteLow
	}
	err := write(ctx, func(tx *Tx) error { return b.write(tx, rows) })
	for i, row := range queued {
		var rowErr error
		if err != nil {
			rowErr = write(ctx, func(tx *Tx) error { return b.write(tx, rows[i:i+1]) })
		}
		b.finish(ctx, row.done, rowErr)
	}
}

func (b *Batcher[T]) finish(ctx context.Context, done func(error), err error) {
	if done == nil {
		return
	}
	defer func() {
		if recover() != nil {
			b.db.log.ErrorContext(ctx, "batch completion callback panicked", "stack", string(debug.Stack()))
		}
	}()
	done(err)
}
