package db

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

func fixture(t *testing.T, configure func(*Options)) (*DB, *clock.Fake) {
	t.Helper()
	f := clock.NewFake(time.Unix(10, 0))
	o := Options{Path: filepath.Join(t.TempDir(), "watchet.db"), Clock: f, Log: slog.New(slog.DiscardHandler)}
	if configure != nil {
		configure(&o)
	}
	d, err := Open(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		if err := d.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	if err := d.Write(t.Context(), func(tx *Tx) error {
		return execSQL(t.Context(), tx, "CREATE TABLE entries (id INTEGER PRIMARY KEY) STRICT")
	}); err != nil {
		t.Fatal(err)
	}
	return d, f
}

func execSQL(ctx context.Context, tx *Tx, statement string, args ...any) error {
	_, err := tx.ExecContext(ctx, statement, args...)
	return err
}

func entries(t *testing.T, q Querier) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var n int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM entries").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for !condition() {
		select {
		case <-ctx.Done():
			t.Fatal("condition did not become true")
		default:
			runtime.Gosched()
		}
	}
}

func blockWriter(t *testing.T, d *DB) (unblock func(), result <-chan error) {
	t.Helper()
	in := make(chan struct{})
	out := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- d.Write(t.Context(), func(*Tx) error {
			close(in)
			<-out
			return nil
		})
	}()
	unblock = sync.OnceFunc(func() { close(out) })
	t.Cleanup(unblock)
	select {
	case <-in:
	case err := <-done:
		t.Fatalf("writer failed before entry: %v", err)
	}
	return unblock, done
}

func TestS0_DB_1_CommitRollback(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	ctx := t.Context()
	abort := errors.New("abort write")
	err := d.Write(ctx, func(tx *Tx) error {
		if err := execSQL(ctx, tx, "INSERT INTO entries VALUES (1)"); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM entries").Scan(&count); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id FROM entries")
		if err != nil {
			return err
		}
		defer rows.Close()
		if count != 1 || !rows.Next() {
			return errors.New("transaction cannot read its own uncommitted write")
		}
		return abort
	})
	if !errors.Is(err, abort) || entries(t, d.Reader()) != 0 {
		t.Fatalf("rollback error = %v", err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO entries VALUES (1)")
	}); err != nil || entries(t, d.Reader()) != 1 {
		t.Fatalf("commit error = %v", err)
	}
}

func TestS0_DB_2_PanicRollback(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	d, _ := fixture(t, func(o *Options) { o.Log = slog.New(slog.NewTextHandler(&log, nil)) })
	ctx := t.Context()
	err := d.Write(ctx, func(tx *Tx) error {
		if err := execSQL(ctx, tx, "INSERT INTO entries VALUES (1)"); err != nil {
			return err
		}
		panic("fixture panic")
	})
	if !errors.Is(err, ErrPanic) || entries(t, d.Reader()) != 0 ||
		!strings.Contains(log.String(), "TestS0_DB_2_PanicRollback") {
		t.Fatalf("panic error = %v; stack logged = %t", err, strings.Contains(log.String(), "TestS0_DB_2"))
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO entries VALUES (1)")
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS0_DB_4_S0_DB_6_PriorityAndCapacity(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, func(o *Options) { o.QueueNormal, o.QueueLow = 2, 1 })
	release, active := blockWriter(t, d)
	order := make(chan string, 3)
	var results []<-chan error
	for i, item := range []struct {
		name  string
		write func(context.Context, func(*Tx) error) error
	}{{"L1", d.WriteLow}, {"N1", d.Write}, {"N2", d.Write}} {
		done := make(chan error, 1)
		results = append(results, done)
		go func() {
			done <- item.write(t.Context(), func(*Tx) error {
				order <- item.name
				return nil
			})
		}()
		waitFor(t, func() bool {
			stat := d.Stats()
			return stat.QueueLow+stat.QueueNormal == i+1
		})
	}
	for _, write := range []func(context.Context, func(*Tx) error) error{d.Write, d.WriteLow} {
		err := write(t.Context(), func(*Tx) error { return errors.New("queued a rejected write") })
		if !errors.Is(err, ErrBusy) {
			t.Fatalf("overflow = %v, want busy", err)
		}
	}
	release()
	for _, done := range append(results, active) {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"N1", "N2", "L1"} {
		if got := <-order; got != want {
			t.Fatalf("order = %q, want %q", got, want)
		}
	}
	if d.Stats().Busy != 2 {
		t.Fatal("writer failed to count busy rejections")
	}
}

func TestS0_DB_5_QueueExpiryAndCancellation(t *testing.T) {
	t.Parallel()
	d, f := fixture(t, func(o *Options) { o.WaitDefault = time.Second })
	release, active := blockWriter(t, d)
	unexpected := func(*Tx) error { return errors.New("expired request ran") }
	timeout := make(chan error, 1)
	go func() { timeout <- d.Write(t.Context(), unexpected) }()
	waitFor(t, func() bool { return d.Stats().QueueNormal == 1 })
	f.Advance(time.Second)
	if err := <-timeout; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queue timeout = %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	pending := make(chan error, 1)
	go func() { pending <- d.Write(ctx, unexpected) }()
	waitFor(t, func() bool { return d.Stats().QueueNormal == 1 })
	cancel()
	if err := <-pending; !errors.Is(err, context.Canceled) {
		t.Fatalf("queue cancellation = %v", err)
	}
	release()
	if err := <-active; err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	err := d.Write(ctx, func(tx *Tx) error {
		if err := execSQL(tx.Context(), tx, "INSERT INTO entries VALUES (1)"); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || entries(t, d.Reader()) != 0 {
		t.Fatalf("active cancellation = %v", err)
	}
}

func TestS0_DB_7_AfterCommit(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	var calls []int
	ctx := t.Context()
	err := d.Write(ctx, func(tx *Tx) error {
		tx.AfterCommit(func() { calls = append(calls, 1) })
		tx.AfterCommit(func() { panic("callback fixture") })
		tx.AfterCommit(func() {
			calls = append(calls, 2)
			// A callback can submit a write because it runs off the writer.
			if err := d.Write(ctx, func(*Tx) error { return nil }); err != nil {
				calls = append(calls, -1)
			}
		})
		return execSQL(ctx, tx, "INSERT INTO entries VALUES (1)")
	})
	if err != nil || !slices.Equal(calls, []int{1, 2}) || entries(t, d.Reader()) != 1 {
		t.Fatalf("callbacks = %v, error = %v", calls, err)
	}
	abort := errors.New("abort")
	err = d.Write(ctx, func(tx *Tx) error {
		tx.AfterCommit(func() { calls = append(calls, -1) })
		return abort
	})
	if !errors.Is(err, abort) || !slices.Equal(calls, []int{1, 2}) {
		t.Fatalf("callbacks on rollback = %v, error = %v", calls, err)
	}
}

func TestS0_DB_9_S0_DB_11_TimeAndStats(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	d, f := fixture(t, func(o *Options) {
		o.Log = slog.New(slog.NewTextHandler(&log, nil))
		o.SlowTx = time.Second
	})
	ctx := WithOp(t.Context(), "slow_fixture")
	start := f.Now()
	abort := errors.New("abort")
	if err := d.Write(ctx, func(tx *Tx) error {
		f.Advance(2 * time.Second)
		if tx.Now() != start {
			return errors.New("transaction time changed")
		}
		return abort
	}); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	stat := d.Stats()
	if stat.Commits != 1 || stat.Rollbacks != 1 || stat.DurationCount != 2 ||
		stat.DurationSum != 2*time.Second || stat.DurationMax != 2*time.Second ||
		!strings.Contains(log.String(), "slow_fixture") || !strings.Contains(log.String(), "level=WARN") {
		t.Fatalf("stats = %+v, log = %q", stat, log.String())
	}
}

func TestS0_DB_10_DrainOnClose(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	release, active := blockWriter(t, d)
	enqueued := make(chan error, 1)
	go func() { enqueued <- d.Write(t.Context(), func(*Tx) error { return nil }) }()
	waitFor(t, func() bool { return d.Stats().QueueNormal == 1 })
	closed := make(chan error, 1)
	go func() { closed <- d.Close(t.Context()) }()
	waitFor(t, func() bool { return d.isClosing() })
	if err := d.Write(t.Context(), func(*Tx) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Errorf("Write after close = %v", err)
	}
	release()
	for _, ch := range []<-chan error{active, enqueued, closed} {
		if err := <-ch; err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Stat(d.path + "-wal"); err == nil && info.Size() != 0 {
		t.Fatalf("WAL size after close = %d", info.Size())
	}
}

func TestS0_DB_21_EmptyFileIsNew(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "watchet.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := Open(t.Context(), Options{Path: path, Clock: clock.NewFake(time.Unix(10, 0)), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	}()
	var mode int
	if err := d.Reader().QueryRowContext(t.Context(), "PRAGMA auto_vacuum").Scan(&mode); err != nil || mode != 2 {
		t.Fatalf("auto_vacuum = %d, %v; want 2", mode, err)
	}
}

func TestS0_DB_12_S0_DB_21_PragmasAndPool(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for _, tc := range []struct {
		q       Querier
		pragmas map[string]string
	}{
		{d.writer, map[string]string{
			"journal_mode": "wal", "synchronous": "2", "foreign_keys": "1", "busy_timeout": "5000",
			"journal_size_limit": "67108864", "wal_autocheckpoint": "1000", "trusted_schema": "0", "cache_size": "-8000", "auto_vacuum": "2", "page_size": "4096", "mmap_size": "0",
		}},
		{d.Reader(), map[string]string{"query_only": "1", "foreign_keys": "1", "busy_timeout": "5000", "trusted_schema": "0", "cache_size": "-2000"}},
	} {
		for key, want := range tc.pragmas {
			var got string
			if err := tc.q.QueryRowContext(ctx, "PRAGMA "+key).Scan(&got); err != nil || got != want {
				t.Errorf("PRAGMA %s = %q, error = %v, want %q", key, got, err, want)
			}
		}
	}
	if err := d.Reader().QueryRowContext(ctx, "INSERT INTO entries VALUES (1) RETURNING id").Scan(new(int)); err == nil {
		t.Fatal("reader accepted a write")
	}
	start := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			<-start
			rows, err := d.Reader().QueryContext(ctx, "SELECT id FROM entries")
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					t.Error(err)
				}
				return
			}
			defer rows.Close()
			select {
			case <-release:
			case <-ctx.Done():
			}
		})
	}
	close(start)
	waitFor(t, func() bool { return d.reader.Stats().InUse == 4 && d.reader.Stats().WaitCount >= 16 })
	if d.reader.Stats().OpenConnections > 4 {
		t.Fatal("read pool exceeded limit")
	}
	cancel()
	wg.Wait()
}

func TestS0_DB_18_DiskGuard(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, func(o *Options) { o.MinFreeBytes = 100 << 20 })
	ctx := t.Context()
	free := uint64(97 << 20)
	d.statfs = func(string) (uint64, error) { return free, nil }
	if err := d.CheckDisk(ctx); err == nil || !strings.Contains(err.Error(), "free 97 MB < 100 MB") || !d.DiskLow() {
		t.Fatalf("CheckDisk = %v, low = %t", err, d.DiskLow())
	}
	if err := d.WriteGrowth(ctx, func(*Tx) error { return errors.New("growth ran") }); !errors.Is(err, ErrDiskLow) {
		t.Fatalf("growth write = %v", err)
	}
	for _, write := range []func(context.Context, func(*Tx) error) error{d.Write, d.WriteLow} {
		if err := write(ctx, func(*Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	for _, growth := range []bool{true, false} {
		b := NewBatcher(d, BatcherOptions{Name: "guard", FlushEvery: time.Hour, MaxRows: 1, QueueCap: 1, Low: !growth, Growth: growth},
			func(*Tx, []int) error { return nil })
		done := make(chan error, 1)
		if err := b.Add(1, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
		if err := b.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; errors.Is(err, ErrDiskLow) != growth {
			t.Fatalf("batch with growth %t = %v", growth, err)
		}
	}
	free = 109 << 20
	if err := d.CheckDisk(ctx); err == nil || !d.DiskLow() {
		t.Fatalf("hysteresis cleared early: %v", err)
	}
	free = 110 << 20
	if err := d.CheckDisk(ctx); err != nil || d.DiskLow() {
		t.Fatalf("disk did not recover: %v", err)
	}
	if err := d.WriteGrowth(ctx, func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestS0_DB_19_WALWarning(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	d, f := fixture(t, func(o *Options) { o.Log = slog.New(slog.NewTextHandler(&log, nil)) })
	d.walBytes = func() (int64, error) { return 257 << 20, nil }
	d.statfs = func(string) (uint64, error) { return 100, nil }
	for _, advance := range []time.Duration{0, 30 * time.Minute, 30 * time.Minute} {
		f.Advance(advance)
		if err := d.CheckDisk(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Count(log.String(), "wal_bytes=269484032") != 2 {
		t.Fatalf("WAL warning log = %s", log.String())
	}
}

func TestS0_STORE_1_IDs(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(10, 0))
	previous := NewID(f)
	for range 100 {
		if id := NewID(f); len(id) != 26 || id <= previous || id[:10] != previous[:10] {
			t.Fatalf("unordered ULIDs: %s, %s", previous, id)
		} else {
			previous = id
		}
	}
}

func TestSnapshot(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, "INSERT INTO entries VALUES (1)") }); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "result.db")
	if err := d.Snapshot(ctx, dst); err != nil {
		t.Fatal(err)
	}
	if err := d.Snapshot(ctx, dst); !errors.Is(err, os.ErrExist) {
		t.Errorf("snapshot overwrite = %v", err)
	}
	copyDB, err := sql.Open("sqlite", dst)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := copyDB.Close(); err != nil {
			t.Error(err)
		}
	})
	if count := entries(t, copyDB); count != 1 {
		t.Fatalf("snapshot entries = %d", count)
	}
}
