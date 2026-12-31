package sites

import (
	"context"
	"errors"
	"math"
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
		facts := status.Facts{State: site.Status, Uptime: percent(summary.Windows["d90"]), Days: make([]status.Day, len(summary.Days))}
		for i, day := range summary.Days {
			facts.Days[i] = status.Day{Day: day.Day, Uptime: percent(day.Pct), MaintenanceS: day.MaintS}
		}
		out[site.ID] = facts
	}
	return out, nil
}

// percent turns a share of four places into percent without the noise of a float.
func percent(share *float64) *float64 {
	if share == nil {
		return nil
	}
	value := math.Round(*share*10000) / 100
	return &value
}
