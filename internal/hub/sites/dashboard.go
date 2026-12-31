package sites

import (
	"context"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/settings"
)

type summaryRow struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Uptime24H *float64 `json:"uptime_24h"`
	AvgMS24H  *int64   `json:"avg_ms_24h"`
}

type siteSummary struct {
	Total    int          `json:"total"`
	Up       int          `json:"up"`
	Down     int          `json:"down"`
	Degraded int          `json:"degraded"`
	Unknown  int          `json:"unknown"`
	Paused   int          `json:"paused"`
	Rows     []summaryRow `json:"rows"`
}

// SiteSummary returns workspace counts and the first 100 sites by status.
func (s *Service) SiteSummary(ctx context.Context, ws string) (any, error) {
	q := s.db.Reader()
	items, err := siteRows(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(ranks))
	for _, item := range items {
		counts[item.Status]++
	}
	slices.SortFunc(items, func(a, b Site) int { return compareSite(a, b, true) })
	visible := items[:min(len(items), 100)]
	totals, err := s.uptime24(ctx, q, ws, visible)
	if err != nil {
		return nil, err
	}
	out := siteSummary{
		Total: len(items), Up: counts[up], Down: counts[down], Degraded: counts[degraded],
		Paused: counts[paused], Unknown: counts[unknown], Rows: make([]summaryRow, 0, len(visible)),
	}
	for _, item := range visible {
		day := totals[item.ID]
		out.Rows = append(out.Rows, summaryRow{
			ID: item.ID, Name: item.Name, Status: item.Status, Uptime24H: day.pct(), AvgMS24H: day.avg(),
		})
	}
	return out, nil
}

// SSLSummary returns disjoint certificate state counts for enabled targets.
func (s *Service) SSLSummary(ctx context.Context, ws string) (any, error) {
	q := s.db.Reader()
	cfg, err := settings.Get(ctx, q)
	if err != nil {
		return nil, err
	}
	targets, err := enabledTargets(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := map[string]int{"total": len(targets)}
	for _, state := range TargetStates() {
		out[state] = 0
	}
	for _, target := range targets {
		out[certificateView(target, nil, now, warnDays(target, cfg), cfg.DomainWarnD).State]++
	}
	return out, nil
}
