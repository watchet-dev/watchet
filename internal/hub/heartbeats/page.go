package heartbeats

import (
	"context"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/status"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// PageFacts tells a status page about heartbeats: the state and the uptime of 90 days by day of the page's zone, never
// a ping URL or what a run said (S21-BLK-3).
func (s *Service) PageFacts(ctx context.Context, ws string, ids []string, loc *time.Location) (map[string]status.Facts, error) {
	q := s.db.Reader()
	items, err := listHeartbeats(ctx, q, ws, "", "", -1)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	days := status.LastDays(now, status.UptimeDays, loc)
	from, to := days[0].UnixMilli(), now.UnixMilli()
	logs, err := statusLogs(ctx, q, ids, from)
	if err != nil {
		return nil, err
	}
	cover, err := windows.CoverOf(ctx, q, ws, windows.Heartbeat, from, to)
	if err != nil {
		return nil, err
	}
	out := make(map[string]status.Facts, len(ids))
	for _, h := range items {
		if !slices.Contains(ids, h.ID) {
			continue
		}
		log, covered := logs[h.ID], cover.For(h.ID)
		facts := status.Facts{State: h.Status, Uptime: uptime(log, from, to, covered), Days: status.EmptyDays(days)}
		if h.Status == statusNew {
			facts.State = status.Unknown
		}
		for i := range days {
			end := to
			if i+1 < len(days) {
				end = days[i+1].UnixMilli()
			}
			t := tallyLog(log, days[i].UnixMilli(), end, covered)
			facts.Days[i].Uptime, facts.Days[i].MaintenanceS = t.pct(), t.maint/1000
		}
		out[h.ID] = facts
	}
	return out, nil
}
