package sites

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/status"
)

// PageFacts tells a status page about sites: the state and the uptime of 90 days by UTC day, never an address, a
// check or a DNS record (S21-BLK-3). The uptime shares the cache of the site's own page.
func (s *Service) PageFacts(ctx context.Context, ws string, ids []string, _ *time.Location) (map[string]status.Facts, error) {
	items, err := siteRows(ctx, s.db.Reader(), ws)
	if err != nil {
		return nil, err
	}
	out := make(map[string]status.Facts, len(ids))
	for _, site := range items {
		if !slices.Contains(ids, site.ID) {
			continue
		}
		summary, err := s.SiteUptime(ctx, ws, site.ID, status.UptimeDays)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		facts := status.Facts{State: site.Status, Uptime: percent(honest(summary.Windows["d90"], summary.Days)), Days: make([]status.Day, len(summary.Days))}
		for i, day := range summary.Days {
			facts.Days[i] = status.Day{Day: day.Day, Uptime: percent(day.Pct), MaintenanceS: day.MaintS}
		}
		out[site.ID] = facts
	}
	return out, nil
}

// honest keeps downtime from reading as 100 percent: the share is rounded to four places, which hides a few minutes in
// 90 days.
func honest(share *float64, days []UptimeDay) *float64 {
	if share == nil || *share < 1 || !slices.ContainsFunc(days, func(d UptimeDay) bool { return d.Pct != nil && *d.Pct < 1 }) {
		return share
	}
	value := 0.9999
	return &value
}

func percent(share *float64) *float64 {
	if share == nil {
		return nil
	}
	value := *share * 100
	return &value
}
