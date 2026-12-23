package backups

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/status"
)

// PageFacts tells a status page about backup jobs: which of the last 30 days had a good backup and which only failed
// ones, never a size, a target or an error (S21-BLK-4).
func (s *Service) PageFacts(ctx context.Context, ws string, ids []string, loc *time.Location) (map[string]status.Facts, error) {
	days := status.LastDays(s.clock.Now(), status.HistoryDays, loc)
	runs, err := finishedRuns(ctx, s.db.Reader(), ws, ids, days[0].UnixMilli())
	if err != nil {
		return nil, err
	}
	out := make(map[string]status.Facts, len(ids))
	for _, id := range ids {
		out[id] = status.Facts{Days: status.EmptyDays(days)}
	}
	for _, run := range runs {
		day := &out[run.job].Days[status.DayIndex(days, time.UnixMilli(run.at))]
		if run.ok {
			day.Backup = "ok"
		} else if day.Backup == "" {
			day.Backup = "failed"
		}
	}
	return out, nil
}
