package db

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func batchWriter(ctx context.Context) func(*Tx, []int) error {
	return func(tx *Tx, rows []int) error {
		for _, row := range rows {
			if err := execSQL(ctx, tx, "INSERT INTO entries VALUES (?)", row); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestS0_DB_14_FlushSizeAndTime(t *testing.T) {
	t.Parallel()
	d, f := fixture(t, nil)
	b := NewBatcher(d, BatcherOptions{Name: "flush", FlushEvery: time.Second, MaxRows: 2, QueueCap: 8}, batchWriter(t.Context()))
	b.Start(t.Context())
	ctx := t.Context()
	t.Cleanup(func() {
		if err := b.Stop(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	done := make(chan error, 3)
	add := func(row int) {
		t.Helper()
		if err := b.Add(row, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
	}
	add(1)
	waitFor(t, func() bool { return f.Waiters() > 0 })
	f.Advance(500 * time.Millisecond)
	if entries(t, d.Reader()) != 0 {
		t.Fatal("batch flushed early")
	}
	add(2)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if d.Stats().Commits != 2 || entries(t, d.Reader()) != 2 {
		t.Fatal("row count threshold did not flush in one write")
	}
	add(3)
	waitFor(t, func() bool { return f.Waiters() > 0 })
	f.Advance(time.Second)
	if err := <-done; err != nil || entries(t, d.Reader()) != 3 {
		t.Fatalf("elapsed threshold error = %v", err)
	}
}

func TestS0_DB_14_WeightLimit(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	var batches [][]int
	b := NewBatcher(d, BatcherOptions{Name: "weight", FlushEvery: time.Hour, MaxRows: 3, QueueCap: 10}, func(_ *Tx, rows []int) error {
		batches = append(batches, rows)
		return nil
	})
	b.LimitWeight(10, func(row int) int { return row })
	for _, row := range []int{4, 6, 1, 20, 1, 1, 1, 1} {
		if err := b.Add(row, nil); err != nil {
			t.Fatal(err)
		}
	}
	b.Start(t.Context())
	if err := b.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := [][]int{{4, 6}, {1}, {20}, {1, 1, 1}, {1}}; !reflect.DeepEqual(batches, want) {
		t.Fatalf("batches = %v, want %v", batches, want)
	}
}

func TestS0_DB_15_PoisonRow(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	b := NewBatcher(d, BatcherOptions{Name: "poison", FlushEvery: time.Hour, MaxRows: 10, QueueCap: 10, Low: true}, batchWriter(t.Context()))
	b.Start(t.Context())
	done := make(chan error, 10)
	for i := range 10 {
		if err := b.Add(i%9, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	errorsSeen := 0
	for range 10 {
		if err := <-done; err != nil {
			errorsSeen++
		}
	}
	if errorsSeen != 1 || entries(t, d.Reader()) != 9 {
		t.Fatalf("poison row failures = %d", errorsSeen)
	}
}

func TestS0_DB_17_FlushAfterContextEnds(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	b := NewBatcher(d, BatcherOptions{Name: "cancel", FlushEvery: time.Hour, MaxRows: 10, QueueCap: 10}, batchWriter(t.Context()))
	ctx, cancel := context.WithCancel(t.Context())
	b.Start(ctx)
	result := make(chan error, 1)
	if err := b.Add(1, func(err error) { result <- err }); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := b.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil || entries(t, d.Reader()) != 1 {
		t.Fatalf("row after cancelled context: %v, %d entries", err, entries(t, d.Reader()))
	}
}

func TestS0_DB_16_S0_DB_17_FullAndStop(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	b := NewBatcher(d, BatcherOptions{Name: "full", FlushEvery: time.Hour, MaxRows: 2, QueueCap: 2}, batchWriter(t.Context()))
	if err := b.Add(1, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Add(2, nil); err != nil {
		t.Fatal(err)
	}
	called := make(chan struct{}, 1)
	if err := b.Add(3, func(error) { called <- struct{}{} }); !errors.Is(err, ErrBusy) {
		t.Fatalf("full batch queue = %v", err)
	}
	if err := b.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := b.Add(4, nil); !errors.Is(err, ErrClosed) || entries(t, d.Reader()) != 2 {
		t.Fatalf("stopped batch queue = %v", err)
	}
	select {
	case <-called:
		t.Fatal("rejected row callback ran")
	default:
	}
}
