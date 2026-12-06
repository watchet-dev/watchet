package hostmetrics

import (
	"context"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

const minuteTick = 15 * time.Second

var errMinutesPending = errors.New("minutes pending")

func eligibleMinute(now time.Time) int64 {
	return now.Add(-135 * time.Second).Truncate(time.Minute).Unix()
}

func (s *Service) initializeMinutes(ctx context.Context) error {
	return s.db.Write(db.WithOp(ctx, "metrics_minute_init"), func(tx *db.Tx) error {
		ctx := tx.Context()
		state, err := readState(ctx, tx)
		if err != nil || state.minuteDone != 0 {
			return err
		}
		scopes, err := allServerScopes(ctx, tx)
		if err != nil {
			return err
		}
		first, err := firstRawStamp(ctx, tx, scopes, 1)
		if err != nil {
			return err
		}
		state.minuteDone = eligibleMinute(tx.Now())
		if first != nil {
			state.minuteDone = min(state.minuteDone, minuteStart(*first)-60)
		}
		return saveState(ctx, tx, state)
	})
}

func minuteStart(ts int64) int64 { return time.Unix(ts, 0).Truncate(time.Minute).Unix() }
func hourStart(ts int64) int64   { return time.Unix(ts, 0).Truncate(time.Hour).Unix() }

func (s *Service) minuteLoop(ctx context.Context, ticker clock.Ticker) {
	defer close(s.minutesDone)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
			err := s.processMinutes(ctx)
			s.mu.Lock()
			s.minuteErr = err
			s.mu.Unlock()
		}
	}
}

func (s *Service) processMinutes(ctx context.Context) error {
	for {
		var progress bool
		err := s.db.WriteLow(db.WithOp(ctx, "metrics_minute"), func(tx *db.Tx) error {
			moved, err := advanceMinutes(ctx, tx)
			if err != nil {
				return err
			}
			count, err := repairMinutes(ctx, tx)
			progress = moved || count > 0
			return err
		})
		if err != nil || !progress {
			return err
		}
	}
}

func advanceMinutes(ctx context.Context, tx *db.Tx) (bool, error) {
	state, err := readState(ctx, tx)
	eligible := eligibleMinute(tx.Now())
	if err != nil || state.minuteDone >= eligible {
		return false, err
	}
	scopes, err := allServerScopes(ctx, tx)
	if err != nil {
		return false, err
	}
	from := state.minuteDone + 60
	first, err := firstRawStamp(ctx, tx, scopes, from)
	if err != nil {
		return false, err
	}
	next := eligible
	if first != nil {
		next = min(next, minuteStart(*first)-60)
	}
	if next >= from {
		state.minuteDone = next
		return true, saveState(ctx, tx, state)
	}

	counts := make([]int, min(60, (eligible-from)/60+1))
	counted, err := countRawMinutes(ctx, tx, scopes, from, counts)
	if err != nil {
		return false, err
	}
	to := from + 60*int64(rangeLength(counts[:counted]))
	for _, scope := range scopes {
		if err := rollupMinutes(ctx, tx, scope, from, to); err != nil {
			return false, err
		}
	}
	state.minuteDone = to - 60
	return true, saveState(ctx, tx, state)
}

// maxRangeRows caps the raw rows of one minute range; a single denser minute is processed whole.
const maxRangeRows = 20000

func rangeLength(counts []int) int {
	var total int
	for i, n := range counts {
		if i > 0 && total+n > maxRangeRows {
			return i
		}
		total += n
	}
	return len(counts)
}

func repairMinutes(ctx context.Context, tx *db.Tx) (int, error) {
	rows, err := nextDirty(ctx, tx)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	mark, err := metricsWatermark(ctx, tx)
	if err != nil {
		return 0, err
	}
	type dirtyHour struct {
		scope serverScope
		ts    int64
	}
	hours := make(map[dirtyHour]struct{})
	for _, row := range rows {
		if err := rollupMinutes(ctx, tx, row.scope, row.ts, row.ts+60); err != nil {
			return 0, err
		}
		if h := hourStart(row.ts); h <= mark && mark != 0 {
			hours[dirtyHour{row.scope, h}] = struct{}{}
		}
		if err := clearDirty(ctx, tx, row); err != nil {
			return 0, err
		}
	}
	for h := range hours {
		if err := rollupHour(ctx, tx, h.scope, h.ts); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

func (s *Service) rollup(ctx context.Context, tx *db.Tx, hour time.Time) error {
	h := hour.Unix()
	state, err := readState(ctx, tx)
	if err != nil {
		return err
	}
	if state.minuteDone < h+3540 {
		return errMinutesPending
	}
	scopes, err := allServerScopes(ctx, tx)
	if err != nil {
		return err
	}
	dirty, err := hasDirtyHour(ctx, tx, scopes, h)
	if err != nil {
		return err
	}
	if dirty {
		return errMinutesPending
	}
	for _, scope := range scopes {
		if err := rollupHour(ctx, tx, scope, h); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) rollupHealth(ctx context.Context) error {
	q := s.db.Reader()
	state, err := readState(ctx, q)
	if err != nil || state.minuteDone >= s.clock.Now().Add(-10*time.Minute).Unix() {
		return err
	}
	online, err := hasOnlineServers(ctx, q)
	if err != nil || !online {
		return err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.minuteErr != nil {
		return s.minuteErr
	}
	return errors.New("metrics minute rollup is more than 10 minutes behind")
}
