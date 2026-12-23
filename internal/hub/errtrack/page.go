package errtrack

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/status"
)

// PageFacts tells a status page how many events error projects got on each of the last 30 days, never what they were
// (S21-BLK-4).
func (s *Service) PageFacts(ctx context.Context, ws string, ids []string, loc *time.Location) (map[string]status.Facts, error) {
	days := status.LastDays(s.clock.Now(), status.HistoryDays, loc)
	counts, err := hourCounts(ctx, s.db.Reader(), ws, ids, days[0].Unix())
	if err != nil {
		return nil, err
	}
	out := make(map[string]status.Facts, len(ids))
	for _, id := range ids {
		facts := status.Facts{Days: status.EmptyDays(days)}
		for i := range facts.Days {
			facts.Days[i].Events = new(int64)
		}
		out[id] = facts
	}
	for _, c := range counts {
		*out[c.project].Days[status.DayIndex(days, time.Unix(c.ts, 0))].Events += c.n
	}
	return out, nil
}
