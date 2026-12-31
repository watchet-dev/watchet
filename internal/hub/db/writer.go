package db

import (
	"container/list"
	"context"
	"database/sql"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// Tx is a write transaction with a fixed timestamp and commit callbacks.
type Tx struct {
	ctx       context.Context
	sql       *sql.Tx
	now       time.Time
	callbacks []func(context.Context)
}

// ExecContext executes a write statement.
func (t *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.sql.ExecContext(ctx, query, args...)
}

// QueryContext queries multiple rows inside the transaction.
func (t *Tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.sql.QueryContext(ctx, query, args...)
}

// QueryRowContext queries one row inside the transaction.
func (t *Tx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.sql.QueryRowContext(ctx, query, args...)
}

// Now returns the time at which the transaction began.
func (t *Tx) Now() time.Time { return t.now }

// AfterCommit registers a callback to run in the Write caller after commit.
func (t *Tx) AfterCommit(f func()) {
	t.AfterCommitContext(func(context.Context) { f() })
}

// AfterCommitContext passes the original Write context to a post-commit callback.
func (t *Tx) AfterCommitContext(f func(context.Context)) { t.callbacks = append(t.callbacks, f) }

// Context is the caller context marked as running in the writer.
func (t *Tx) Context() context.Context { return t.ctx }

type writerKey struct{}

type opKey struct{}

// WithOp attaches an operation name for transaction diagnostics.
func WithOp(ctx context.Context, op string) context.Context {
	return context.WithValue(ctx, opKey{}, op)
}

type writeRequest struct {
	run     func() writeResult
	expires time.Time
	queue   *list.List
	element *list.Element
	result  chan writeResult
}

type writeResult struct {
	err       error
	callbacks []func(context.Context)
}

// Write queues a normal-priority transaction and waits for its result.
func (d *DB) Write(ctx context.Context, fn func(tx *Tx) error) error {
	return d.submit(ctx, fn, false)
}

// WriteLow queues a transaction behind normal-priority work. It also runs while free disk space is low: deletes,
// repairs, detection and alerts must go on then (S0-DB-18).
func (d *DB) WriteLow(ctx context.Context, fn func(tx *Tx) error) error {
	return d.submit(ctx, fn, true)
}

// WriteGrowth is WriteLow for new data the hub can do without: it returns ErrDiskLow while free disk space is low.
func (d *DB) WriteGrowth(ctx context.Context, fn func(tx *Tx) error) error {
	if d.DiskLow() {
		return ErrDiskLow
	}
	return d.WriteLow(ctx, fn)
}

func (d *DB) submit(ctx context.Context, fn func(*Tx) error, low bool) error {
	if ctx.Value(writerKey{}) != nil {
		return ErrNested
	}
	req := &writeRequest{result: make(chan writeResult, 1)}
	req.run = func() writeResult { return d.execute(ctx, req.expires, fn) }
	timer, err := d.enqueue(ctx, req, low)
	if err != nil {
		return err
	}
	var timeout <-chan time.Time
	if timer != nil {
		defer timer.Stop()
		timeout = timer.C()
	}
	select {
	case result := <-req.result:
		return d.afterCommit(ctx, result)
	case <-ctx.Done():
		if d.removePending(req) {
			return ctx.Err()
		}
	case <-timeout:
		if d.removePending(req) {
			return context.DeadlineExceeded
		}
	}
	return d.afterCommit(ctx, <-req.result)
}

func (d *DB) enqueue(ctx context.Context, req *writeRequest, low bool) (timer clock.Timer, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closing {
		return nil, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	queue, limit := &d.normal, d.queueNormal
	if low {
		queue, limit = &d.low, d.queueLow
	}
	if queue.Len() == limit {
		d.stats.Busy++
		return nil, ErrBusy
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		req.expires = d.clock.Now().Add(d.waitDefault)
		timer = d.clock.NewTimer(d.waitDefault)
	}
	req.queue = queue
	req.element = queue.PushBack(req)
	d.signal()
	return timer, nil
}

func (d *DB) removePending(req *writeRequest) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if req.element == nil {
		return false
	}
	req.queue.Remove(req.element)
	req.element = nil
	return true
}

func (d *DB) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *DB) serve(closePools func() error) {
	defer close(d.done)
	for {
		req, closing := d.next()
		if req != nil {
			req.result <- req.run()
		} else if closing {
			d.closeErr = closePools()
			return
		} else {
			<-d.wake
		}
	}
}

func (d *DB) next() (*writeRequest, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	queue := &d.normal
	if queue.Len() == 0 {
		queue = &d.low
	}
	element := queue.Front()
	if element == nil {
		return nil, d.closing
	}
	req := queue.Remove(element).(*writeRequest)
	req.element = nil
	return req, false
}

func (d *DB) execute(ctx context.Context, expires time.Time, fn func(*Tx) error) (result writeResult) {
	if err := ctx.Err(); err != nil {
		return writeResult{err: err}
	}
	if !expires.IsZero() && !d.clock.Now().Before(expires) {
		return writeResult{err: context.DeadlineExceeded}
	}
	transaction, err := d.writer.BeginTx(ctx, nil)
	if err != nil {
		return writeResult{err: err}
	}
	tx := &Tx{ctx: context.WithValue(ctx, writerKey{}, true), sql: transaction, now: d.clock.Now()}
	defer func() {
		if recover() != nil {
			d.log.ErrorContext(ctx, "write transaction panicked", "stack", string(debug.Stack()))
			result = writeResult{err: fmt.Errorf("transaction: %w", ErrPanic)}
		}
		if result.err != nil {
			// A context cancellation may have already rolled back this transaction.
			_ = transaction.Rollback()
		}
		d.record(ctx, tx.now, result.err == nil)
	}()
	if err := fn(tx); err != nil {
		return writeResult{err: err}
	}
	if err := ctx.Err(); err != nil {
		return writeResult{err: err}
	}
	if err := transaction.Commit(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return writeResult{err: err}
	}
	return writeResult{callbacks: tx.callbacks}
}

func (d *DB) afterCommit(ctx context.Context, result writeResult) error {
	for _, callback := range result.callbacks {
		func() {
			defer func() {
				if recover() != nil {
					d.log.ErrorContext(ctx, "after-commit callback panicked", "stack", string(debug.Stack()))
				}
			}()
			callback(ctx)
		}()
	}
	return result.err
}

func (d *DB) record(ctx context.Context, started time.Time, committed bool) {
	duration := d.clock.Now().Sub(started)
	slow := duration > d.slowTx
	d.mu.Lock()
	if committed {
		d.stats.Commits++
	} else {
		d.stats.Rollbacks++
	}
	d.stats.DurationCount++
	d.stats.DurationSum += duration
	d.stats.DurationMax = max(d.stats.DurationMax, duration)
	if slow {
		d.stats.Slow++
	}
	d.mu.Unlock()
	if slow {
		op, _ := ctx.Value(opKey{}).(string)
		d.log.WarnContext(ctx, "slow write transaction", "op", op, "duration_ms", duration.Milliseconds())
	}
}
