package sites

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// SLA is how a site did over a period (S21-REP-1). Times are in seconds.
type SLA struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Uptime       *float64 `json:"uptime"` // percent, nil without any data
	DownS        int64    `json:"down_s"`
	MaintenanceS int64    `json:"maintenance_s"`
	NoDataS      int64    `json:"no_data_s"`
	Outages      int      `json:"outages"`
	AvgMS        *int64   `json:"avg_ms"`
	KnownS       int64    `json:"-"` // the time the uptime is a share of
}

// UptimePercent is the share of known time that was not down, rounded down to a thousandth: downtime never reads as 100.
func UptimePercent(down, known int64) *float64 {
	if known <= 0 {
		return nil
	}
	value := math.Floor((1-float64(down)/float64(known))*1e5+1e-6) / 1e3
	return &value
}

// liveHours is where the hours begin that may not be rolled up yet, the last three. Everything before them is summed by
// the database, a year of hours of many sites being too much to hold.
func liveHours(now time.Time) time.Time { return now.UTC().Truncate(time.Hour).Add(-2 * time.Hour) }

// Summed reports whether SLAs knows every hour before end: after a stop the rollup has some to catch up on.
func (s *Service) Summed(ctx context.Context, q db.Querier, end time.Time) (bool, error) {
	need := minTime(end, liveHours(s.clock.Now()))
	mark, err := rollupWatermark(ctx, q, need.UnixMilli())
	return !time.UnixMilli(mark).Add(time.Hour).Before(need), err
}

// SLAs returns the figures of the workspace's sites that keep, by name, over [from, to). An hour belongs to the period
// its start falls in.
func (s *Service) SLAs(ctx context.Context, q db.Querier, ws string, keep func(Site) bool, from, to time.Time) ([]SLA, error) {
	items, err := siteRows(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(site Site) bool { return !keep(site) })
	now := s.clock.Now().UTC()
	end := minTime(to, now)
	live := liveHours(now)
	ids := make([]string, len(items))
	for i, site := range items {
		ids[i] = site.ID
	}
	totals, err := sumHours(ctx, q, ws, ids, from, minTime(to, live))
	if err != nil {
		return nil, err
	}
	if end.After(live) {
		start := live
		if from.After(live) {
			start = from.Add(time.Hour - time.Nanosecond).Truncate(time.Hour)
		}
		recent, err := hoursFor(ctx, q, ws, items, start, now)
		if err != nil {
			return nil, err
		}
		for id, hours := range recent {
			total := totals[id]
			for _, h := range hours {
				if h.TS < to.Unix() {
					total.add(h, now)
				}
			}
			totals[id] = total
		}
	}
	spans, err := downSpans(ctx, q, ws, ids, from.UnixMilli(), end.UnixMilli())
	if err != nil {
		return nil, err
	}
	cover, err := windows.CoverOf(ctx, q, ws, windows.Site, from.UnixMilli(), end.UnixMilli())
	if err != nil {
		return nil, err
	}
	out := make([]SLA, len(items))
	for i, site := range items {
		t := totals[site.ID]
		out[i] = SLA{
			ID: site.ID, Name: site.Name, Uptime: UptimePercent(t.down, t.known), DownS: t.down, MaintenanceS: t.maint,
			NoDataS: max(0, int64(end.Sub(from)/time.Second)-t.known-t.maint), AvgMS: t.avg(), KnownS: t.known,
		}
		covered := cover.For(site.ID)
		for _, span := range spans[site.ID] {
			if windows.Overlap(covered, span.From, span.To) < span.To-span.From {
				out[i].Outages++
			}
		}
	}
	return out, nil
}
