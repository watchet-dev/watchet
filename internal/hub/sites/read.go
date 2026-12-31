package sites

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

// SiteItem describes a monitor without its body or headers.
type SiteItem struct {
	Site
	Body      *string  `json:"body,omitempty"`
	Uptime24H *float64 `json:"uptime_24h"`
}

var ranks = map[string]int{down: 0, degraded: 1, unknown: 2, up: 3, paused: 4}

// StatusRank returns the status sort key.
func StatusRank(status string) (int, bool) {
	r, ok := ranks[status]
	return r, ok
}

// SiteFilter holds the case-insensitive search and keyset page parameters.
type SiteFilter struct {
	Query, Status string
	AfterName     string
	AfterID       string
	AfterRank     int
	Limit         int
	OrderByStatus bool
}

func compareSite(a, b Site, statusOrder bool) int {
	if statusOrder && a.Status != b.Status {
		return cmp.Compare(ranks[a.Status], ranks[b.Status])
	}
	if a.Name != b.Name {
		return cmp.Compare(a.Name, b.Name)
	}
	return cmp.Compare(a.ID, b.ID)
}

func (f SiteFilter) accepts(site Site) bool {
	if f.Status != "" && site.Status != f.Status {
		return false
	}
	if f.Query != "" && !strings.Contains(strings.ToLower(site.Name), f.Query) && !strings.Contains(strings.ToLower(site.URL), f.Query) &&
		!strings.Contains(site.Host, f.Query) {
		return false
	}
	if f.AfterID == "" {
		return true
	}
	if f.OrderByStatus && ranks[site.Status] != f.AfterRank {
		return ranks[site.Status] > f.AfterRank
	}
	return site.Name > f.AfterName || site.Name == f.AfterName && site.ID > f.AfterID
}

// ListSites returns one page and computes the uptime of its visible items in bulk.
func (s *Service) ListSites(ctx context.Context, ws string, filter SiteFilter) ([]SiteItem, error) {
	items, err := siteRows(ctx, s.db.Reader(), ws)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(item Site) bool { return !filter.accepts(item) })
	if filter.OrderByStatus {
		slices.SortFunc(items, func(a, b Site) int { return compareSite(a, b, true) })
	}
	items = items[:min(len(items), filter.Limit+1)]
	visible := items[:min(len(items), filter.Limit)]
	totals, err := s.uptime24(ctx, s.db.Reader(), ws, visible)
	if err != nil {
		return nil, err
	}
	page := make([]SiteItem, 0, len(items))
	for _, item := range items {
		page = append(page, SiteItem{Site: item, Uptime24H: totals[item.ID].pct()})
	}
	return page, nil
}

func (s *Service) uptime24(ctx context.Context, q db.Querier, ws string, items []Site) (map[string]uptimeTotals, error) {
	now := s.clock.Now().UTC()
	hours, err := hoursFor(ctx, q, ws, items, now.Truncate(time.Hour).Add(-23*time.Hour), now)
	if err != nil {
		return nil, err
	}
	totals := make(map[string]uptimeTotals, len(hours))
	for id, values := range hours {
		totals[id] = hourWindow(values, now, 24*time.Hour)
	}
	return totals, nil
}

// GetSite returns the requested item and masked configuration; the request body only for a caller that manages
// sites (S2-API-20).
func (s *Service) GetSite(ctx context.Context, ws, id string, manages bool) (SiteView, error) {
	q := s.db.Reader()
	site, err := readSite(ctx, q, ws, id)
	if err != nil {
		return SiteView{}, err
	}
	view, err := s.ViewSite(ctx, q, ws, site)
	if !manages {
		view.Body = nil
	}
	return view, err
}

const uptimeTTL = 5 * time.Minute

type uptimeKey struct {
	ws, id string
	days   int
}

type cachedUptime struct {
	at    time.Time
	value Uptime
}

// SiteUptime returns hour-aligned windows and calendar day summaries, cached per site for uptimeTTL (S2-UP-8).
func (s *Service) SiteUptime(ctx context.Context, ws, id string, days int) (Uptime, error) {
	q := s.db.Reader()
	site, err := readSite(ctx, q, ws, id)
	if err != nil {
		return Uptime{}, err
	}
	now := s.clock.Now().UTC()
	key := uptimeKey{ws, id, days}
	s.uptimeMu.Lock()
	hit, ok := s.uptimeCache[key]
	s.uptimeMu.Unlock()
	if ok && now.Sub(hit.at) < uptimeTTL {
		return hit.value, nil
	}
	start := now.Truncate(time.Hour).Add(-2159 * time.Hour)
	hours, err := hoursFor(ctx, q, ws, []Site{site}, start, now)
	if err != nil {
		return Uptime{}, err
	}
	out := summarizeUptime(hours[id], now, days)
	s.uptimeMu.Lock()
	defer s.uptimeMu.Unlock()
	if s.uptimeCache == nil {
		s.uptimeCache = make(map[uptimeKey]cachedUptime)
	}
	for k, v := range s.uptimeCache {
		if now.Sub(v.at) >= uptimeTTL {
			delete(s.uptimeCache, k)
		}
	}
	s.uptimeCache[key] = cachedUptime{at: now, value: out}
	return out, nil
}

// CheckResult is the public observation payload.
type CheckResult struct {
	TSMS       int64  `json:"ts_ms"`
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code"`
	LatencyMS  int64  `json:"latency_ms"`
	Error      string `json:"error"`
}

// CheckView adds the source of an observation to its public payload.
type CheckView struct {
	CheckResult
	Trigger string `json:"trigger"`
}

func checkResult(c Check) CheckResult {
	return CheckResult{TSMS: c.TSMS, OK: c.OK, StatusCode: c.StatusCode, LatencyMS: c.LatencyMS, Error: c.Error}
}

// ListChecks reads a descending page from a site's check history.
func (s *Service) ListChecks(ctx context.Context, ws, id string, from, to, before int64, limit int) ([]CheckView, error) {
	q := s.db.Reader()
	if _, err := readSite(ctx, q, ws, id); err != nil {
		return nil, err
	}
	checks, err := checkPage(ctx, q, ws, id, from, to, before, limit)
	if err != nil {
		return nil, err
	}
	triggers := [...]string{"scheduled", "retry", "check_now", "not_counted"}
	views := make([]CheckView, 0, len(checks))
	for _, c := range checks {
		views = append(views, CheckView{CheckResult: checkResult(c), Trigger: triggers[c.Trigger]})
	}
	return views, nil
}

// Series holds corresponding latency observations and timestamps.
type Series struct {
	TSMS []int64 `json:"ts_ms"`
	MS   []int64 `json:"ms"`
}

func emptySeries() Series { return Series{TSMS: []int64{}, MS: []int64{}} }

func (s *Series) add(stamp, ms int64) {
	s.TSMS = append(s.TSMS, stamp)
	s.MS = append(s.MS, ms)
}

func hourlySeries(hours []Hour) Series {
	points := emptySeries()
	for _, h := range hours {
		if h.Checks > 0 {
			points.add(h.TS*1000, h.AvgMS)
		}
	}
	return points
}

// DownSpan identifies one period when the stored status was down.
type DownSpan struct {
	FromMS int64 `json:"from_ms"`
	ToMS   int64 `json:"to_ms"`
}

// Latency combines a latency series and the clipped down periods.
type Latency struct {
	Series
	Range string     `json:"range"`
	StepS int        `json:"step_s"`
	Down  []DownSpan `json:"down"`
}

type latencyRange struct {
	duration time.Duration
	step     int
}

var latencyRanges = map[string]latencyRange{
	"1h": {time.Hour, 0}, "24h": {24 * time.Hour, 0},
	"7d": {7 * 24 * time.Hour, 600}, "30d": {30 * 24 * time.Hour, hourS}, "90d": {90 * 24 * time.Hour, hourS},
}

// ValidLatencyRange reports whether a latency range is supported.
func ValidLatencyRange(name string) bool {
	_, ok := latencyRanges[name]
	return ok
}

// SiteLatency returns raw or aggregated latency and overlapping down periods.
func (s *Service) SiteLatency(ctx context.Context, ws, id, name string) (Latency, error) {
	q := s.db.Reader()
	site, err := readSite(ctx, q, ws, id)
	if err != nil {
		return Latency{}, err
	}
	r := latencyRanges[name]
	now := s.clock.Now().UTC()
	start := now.Add(-r.duration)
	points, err := latencySeries(ctx, q, ws, site, start, now, r.step)
	if err != nil {
		return Latency{}, err
	}
	statuses, err := statusWindow(ctx, q, ws, id, start.UnixMilli(), now.UnixMilli())
	if err != nil {
		return Latency{}, err
	}
	out := Latency{Series: points, Range: name, StepS: r.step, Down: []DownSpan{}}
	for i, status := range statuses {
		if status.Status != down {
			continue
		}
		end := now.UnixMilli()
		if i+1 < len(statuses) {
			end = statuses[i+1].TSMS
		}
		if from := max(start.UnixMilli(), status.TSMS); from < end {
			out.Down = append(out.Down, DownSpan{FromMS: from, ToMS: end})
		}
	}
	return out, nil
}

type point struct{ ts, ms int64 }

func latencySeries(ctx context.Context, q db.Querier, ws string, site Site, start, now time.Time, step int) (Series, error) {
	if step == hourS {
		hours, err := hoursFor(ctx, q, ws, []Site{site}, now.Truncate(time.Hour).Add(time.Hour-now.Sub(start)), now)
		return hourlySeries(hours[site.ID]), err
	}
	rows, err := readLatencyPoints(ctx, q, ws, site.ID, start, now, step)
	points := emptySeries()
	for _, row := range rows {
		points.add(row.ts, row.ms)
	}
	return points, err
}

func readSites(ctx context.Context, q db.Querier, ws string, ids []string) ([]Site, error) {
	items := make([]Site, 0, len(ids))
	for _, id := range ids {
		item, err := readSite(ctx, q, ws, id)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// UptimeDays returns the daily summaries of route 99 for the requested sites (S2-API-19).
func (s *Service) UptimeDays(ctx context.Context, ws string, ids []string, days int) (map[string][]UptimeDay, error) {
	q := s.db.Reader()
	items, err := readSites(ctx, q, ws, ids)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	start := now.Truncate(24*time.Hour).AddDate(0, 0, 1-days)
	hours, err := hoursFor(ctx, q, ws, items, start, now)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]UptimeDay, len(items))
	for _, item := range items {
		out[item.ID] = uptimeDays(hours[item.ID], now, days)
	}
	return out, nil
}

// Sparklines returns hourly latency for the requested sites.
func (s *Service) Sparklines(ctx context.Context, ws string, ids []string, count int) (map[string]Series, error) {
	q := s.db.Reader()
	items, err := readSites(ctx, q, ws, ids)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	start := now.Truncate(time.Hour).Add(time.Duration(1-count) * time.Hour)
	result, err := hoursFor(ctx, q, ws, items, start, now)
	if err != nil {
		return nil, err
	}
	series := make(map[string]Series, len(result))
	for id, hours := range result {
		series[id] = hourlySeries(hours)
	}
	return series, nil
}

// TargetFilter describes the SSL state and keyset cursor.
type TargetFilter struct {
	State, AfterHost string
	AfterPort, Limit int
	AfterExpiry      int64
}

// TargetStates lists the valid derived certificate states.
func TargetStates() []string {
	return []string{"pending", "ok", "expiring", "expired", "invalid", "error"}
}

// TargetExpiryKey is the SSL list's first sort key, with missing certificates last.
func TargetExpiryKey(v TargetView) int64 {
	if v.NotAfterMS == nil {
		return math.MaxInt64
	}
	return *v.NotAfterMS
}

// ListTargets returns a page of certificate targets and their linked sites.
func (s *Service) ListTargets(ctx context.Context, ws string, filter TargetFilter) ([]TargetView, error) {
	q := s.db.Reader()
	cfg, err := settings.Get(ctx, q)
	if err != nil {
		return nil, err
	}
	targets, err := targetPageRows(ctx, q, ws, filter)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	items := make([]TargetView, 0, min(filter.Limit, len(targets)))
	for _, target := range targets {
		view := certificateView(target, nil, now, warnDays(target, cfg), cfg.DomainWarnD)
		if filter.State != "" && view.State != filter.State {
			continue
		}
		view.Sites, err = targetSites(ctx, q, ws, target.ID)
		if err != nil {
			return nil, err
		}
		items = append(items, view)
		if len(items) > filter.Limit {
			break
		}
	}
	return items, nil
}

// GetTarget returns one certificate target and its derived fields.
func (s *Service) GetTarget(ctx context.Context, ws, id string) (TargetView, error) {
	q := s.db.Reader()
	target, err := readTarget(ctx, q, ws, id)
	if err != nil {
		return TargetView{}, err
	}
	return s.ViewTarget(ctx, q, ws, target)
}
