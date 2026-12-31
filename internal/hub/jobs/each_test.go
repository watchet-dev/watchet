package jobs

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestS0_JOB_7_EachObjectOnItsOwn(t *testing.T) {
	t.Parallel()
	broken := errors.New("broken row")
	self := func(s string) string { return s }
	var seen []string
	err := Each(t.Context(), []string{"a", "bad", "b", "panic", "c"}, self, func(_ context.Context, s string) error {
		seen = append(seen, s)
		switch s {
		case "bad":
			return broken
		case "panic":
			panic("fixture")
		}
		return nil
	})
	if !slices.Equal(seen, []string{"a", "bad", "b", "panic", "c"}) {
		t.Fatalf("objects reached = %v", seen)
	}
	if !errors.Is(err, broken) || !strings.Contains(err.Error(), "bad: broken row") || !strings.Contains(err.Error(), "panic: panicked") {
		t.Fatalf("error = %v", err)
	}

	err = Each(t.Context(), strings.Split(strings.Repeat("x", 9), ""), self, func(context.Context, string) error { return broken })
	if err == nil || strings.Count(err.Error(), "broken row") != 5 || !strings.Contains(err.Error(), "and 4 more") {
		t.Fatalf("error of many objects = %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	err = Each(ctx, []string{"a", "b"}, self, func(context.Context, string) error { calls++; cancel(); return nil })
	if calls != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("after the job ended: %d calls, %v", calls, err)
	}
}
