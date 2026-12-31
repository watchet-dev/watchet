package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
)

// maxEachErrors bounds how many objects the error of one run names.
const maxEachErrors = 5

// Each runs one step of a job for every object, so that an object that fails or panics does not stop those after it
// (S0-JOB-7). It ends early only with the job's context. The error names the first objects that failed.
func Each[T any](ctx context.Context, items []T, name func(T) string, run func(context.Context, T) error) error {
	var failed []error
	count := 0
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			failed = append(failed, err)
			break
		}
		if err := guarded(ctx, item, name, run); err != nil {
			if count++; count <= maxEachErrors {
				failed = append(failed, fmt.Errorf("%s: %w", name(item), err))
			}
		}
	}
	if more := count - maxEachErrors; more > 0 {
		failed = append(failed, fmt.Errorf("and %d more", more))
	}
	return errors.Join(failed...)
}

func guarded[T any](ctx context.Context, item T, name func(T) string, run func(context.Context, T) error) (err error) {
	defer func() {
		if recover() != nil {
			slog.ErrorContext(ctx, "job step panicked", "object", name(item), "stack", string(debug.Stack()))
			err = errors.New("panicked")
		}
	}()
	return run(ctx, item)
}
