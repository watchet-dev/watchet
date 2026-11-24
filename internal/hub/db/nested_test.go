package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestS0_DB_3_NestedWrite(t *testing.T) {
	t.Parallel()
	d, _ := fixture(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := d.Write(ctx, func(tx *Tx) error {
		fn := func(*Tx) error { return errors.New("nested write ran") }
		if err := d.Write(tx.Context(), fn); !errors.Is(err, ErrNested) {
			return fmt.Errorf("expected ErrNested, got %w", err)
		}
		if err := d.WriteLow(WithOp(tx.Context(), "nested"), fn); !errors.Is(err, ErrNested) {
			return fmt.Errorf("expected ErrNested, got %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
