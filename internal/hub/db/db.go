// Package db owns SQLite connections and serializes hub writes.
package db

import (
	"container/list"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"

	_ "modernc.org/sqlite" // Register the CGO-free SQLite driver with database/sql.
)

var (
	ErrBusy     = errors.New("writer queue is full")
	ErrClosed   = errors.New("writer is closed")
	ErrNested   = errors.New("nested write")
	ErrDiskLow  = errors.New("free disk space is low")
	ErrPanic    = errors.New("panic in write transaction")
	ErrNotFound = errors.New("row not found")
)

// Options configures SQLite, the writer and the disk guard.
type Options struct {
	Path                string
	Clock               clock.Clock
	Log                 *slog.Logger
	ReadConns           int
	QueueNormal         int
	QueueLow            int
	WaitDefault         time.Duration
	SlowTx              time.Duration
	MinFreeBytes        uint64
	NoCheckpointOnClose bool
}

// Querier is the read interface shared by the read pool and transactions.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DB manages the serialized writer and bounded read pool.
type DB struct {
	path                  string
	clock                 clock.Clock
	log                   *slog.Logger
	writer, reader        *sql.DB
	waitDefault, slowTx   time.Duration
	queueNormal, queueLow int
	minFreeBytes          uint64
	statfs                func(string) (uint64, error)
	walBytes              func() (int64, error)

	mu          sync.Mutex
	normal, low list.List
	wake        chan struct{}
	done        chan struct{}
	closing     bool
	closeErr    error
	stats       Stats
	warnAfter   time.Time
}

// Stats is a snapshot of queue depth, transaction timing and disk state.
type Stats struct {
	QueueNormal, QueueLow                         int
	Commits, Rollbacks, Busy, Slow, DurationCount uint64
	DurationSum, DurationMax                      time.Duration
	DiskFreeBytes                                 uint64
	DiskLow                                       bool
}

// Open configures SQLite and starts the writer. It does not apply migrations.
func Open(ctx context.Context, o Options) (*DB, error) {
	if o.Clock == nil || o.Path == "" {
		return nil, errors.New("db: path and clock required")
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.ReadConns <= 0 {
		o.ReadConns = 4
	}
	if o.QueueNormal <= 0 {
		o.QueueNormal = 1024
	}
	if o.QueueLow <= 0 {
		o.QueueLow = 256
	}
	if o.WaitDefault <= 0 {
		o.WaitDefault = 5 * time.Second
	}
	if o.SlowTx <= 0 {
		o.SlowTx = 250 * time.Millisecond
	}
	path, err := filepath.Abs(o.Path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fresh, err := createDBFile(path)
	if err != nil {
		return nil, fmt.Errorf("open database file: %w", err)
	}
	if !fresh {
		// An empty file is left behind when a first start fails before SQLite writes a page.
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("open database file: %w", err)
		}
		fresh = info.Size() == 0
	}
	if !fresh {
		if err := checkOpenedVersion(ctx, path); err != nil {
			return nil, err
		}
	}
	writer, err := openWriter(ctx, path, fresh)
	if err != nil {
		return nil, err
	}
	reader, err := sql.Open("sqlite", sqliteDSN(path, "", "query_only(ON)", "foreign_keys(ON)", "trusted_schema(OFF)", "cache_size(-2000)"))
	if err != nil {
		return nil, errors.Join(err, writer.Close())
	}
	reader.SetMaxOpenConns(o.ReadConns)
	reader.SetMaxIdleConns(min(o.ReadConns, 2))
	if err := reader.PingContext(ctx); err != nil {
		return nil, errors.Join(err, reader.Close(), writer.Close())
	}
	d := &DB{
		path: path, clock: o.Clock, log: o.Log, writer: writer, reader: reader,
		waitDefault: o.WaitDefault, slowTx: o.SlowTx, queueNormal: o.QueueNormal, queueLow: o.QueueLow,
		minFreeBytes: o.MinFreeBytes, statfs: freeBytes,
		wake: make(chan struct{}, 1), done: make(chan struct{}),
		walBytes: func() (int64, error) {
			info, err := os.Stat(path + "-wal")
			if err != nil {
				return 0, err
			}
			return info.Size(), nil
		},
	}
	go d.serve(func() error {
		if o.NoCheckpointOnClose {
			return errors.Join(d.reader.Close(), d.writer.Close())
		}
		return d.closePools(context.WithoutCancel(ctx))
	})
	return d, nil
}

func createDBFile(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	switch {
	case errors.Is(err, os.ErrExist):
		return false, nil
	case err != nil:
		return false, err
	default:
		return true, f.Close()
	}
}

func openWriter(ctx context.Context, path string, fresh bool) (*sql.DB, error) {
	writer, err := sql.Open("sqlite", sqliteDSN(path, "immediate", "synchronous(FULL)", "foreign_keys(ON)",
		"journal_size_limit(67108864)", "wal_autocheckpoint(1000)", "trusted_schema(OFF)", "cache_size(-8000)"))
	if err != nil {
		return nil, err
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	if fresh {
		if _, err := writer.ExecContext(ctx, "PRAGMA auto_vacuum = INCREMENTAL"); err != nil {
			return nil, errors.Join(err, writer.Close())
		}
	}
	var mode string
	if err := writer.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return nil, errors.Join(err, writer.Close())
	}
	if mode != "wal" {
		return nil, errors.Join(fmt.Errorf("SQLite journal mode is %s, expected wal", mode), writer.Close())
	}
	return writer, nil
}

func sqliteDSN(path, txLock string, pragmas ...string) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	for _, pragma := range pragmas {
		q.Add("_pragma", pragma)
	}
	if txLock != "" {
		q.Set("_txlock", txLock)
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}
	return u.String()
}

// Reader returns a pool configured to reject writes.
func (d *DB) Reader() Querier { return d.reader }

// Snapshot copies a consistent database image to a new file. The image is
// written under a temporary name and renamed when complete, so dstPath never
// holds a partial copy; a temporary file left by a crash is replaced.
func (d *DB) Snapshot(ctx context.Context, dstPath string) (err error) {
	if d.isClosing() {
		return ErrClosed
	}
	if _, err := os.Lstat(dstPath); err == nil {
		return &os.PathError{Op: "snapshot", Path: dstPath, Err: os.ErrExist}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir, name := filepath.Split(dstPath)
	temp := filepath.Join(dir, "."+name+".tmp")
	if err := os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	created, err := createDBFile(temp)
	if err != nil {
		return err
	}
	if !created {
		return &os.PathError{Op: "snapshot", Path: temp, Err: os.ErrExist}
	}
	err = d.vacuumInto(ctx, temp)
	if err == nil {
		err = syncPath(temp)
	}
	if err == nil {
		err = os.Rename(temp, dstPath)
	}
	if err != nil {
		return errors.Join(err, os.Remove(temp))
	}
	return syncPath(filepath.Dir(dstPath))
}

func (d *DB) vacuumInto(ctx context.Context, path string) (err error) {
	conn, err := sql.Open("sqlite", sqliteDSN(d.path, ""))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	conn.SetMaxOpenConns(1)
	_, err = conn.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

func syncPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// Close drains pending work, checkpoints the WAL and closes both pools.
func (d *DB) Close(ctx context.Context) error {
	d.mu.Lock()
	d.closing = true
	d.signal()
	d.mu.Unlock()
	select {
	case <-d.done:
		return d.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *DB) isClosing() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closing
}

func (d *DB) closePools(ctx context.Context) error {
	var busy, pages, checkpointed int
	err := d.writer.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &pages, &checkpointed)
	if err == nil && busy != 0 {
		err = fmt.Errorf("checkpoint busy: %d of %d WAL pages checkpointed", checkpointed, pages)
	}
	return errors.Join(err, d.reader.Close(), d.writer.Close())
}

// Stats reports queue depths, transaction counters and the last disk check.
func (d *DB) Stats() Stats {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.stats
	s.QueueNormal, s.QueueLow = d.normal.Len(), d.low.Len()
	return s
}
