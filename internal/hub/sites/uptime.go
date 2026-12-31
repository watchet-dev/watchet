package sites

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

const (
	hourS           = 3600
	historyLookback = 48 * time.Hour
)

func summarizeHour(start, end time.Time, created int64, statuses []StatusRow, checks []Check, covered []windows.Span) Hour {
	from, to := start.UnixMilli(), end.UnixMilli()
	h := Hour{TS: start.Unix()}
	edges := []int64{from, to}
	if created > from && created < to {
		edges = append(edges, created)
	}
	for _, status := range statuses {
		if status.TSMS > from && status.TSMS < to {
			edges = append(edges, status.TSMS)
		}
	}
	for _, span := range covered {
		if span.To > from && span.From < to {
			edges = append(edges, max(span.From, from), min(span.To, to))
		}
	}
	var latencies []int64
	var totalMS int64
	for _, check := range checks {
		if check.Trigger == 3 || check.TSMS >= to || coverageEnd(check) <= from {
			continue
		}
		edges = append(edges, max(check.TSMS, from), min(coverageEnd(check), to))
		if check.Trigger == 0 && check.TSMS >= from {
			latencies = append(latencies, check.LatencyMS)
			totalMS += check.LatencyMS
			if !check.OK {
				h.Fails++
			}
		}
	}

	slices.Sort(edges)
	status := unknown
	var coveredUntil, unknownMS, pausedMS, downMS, maintMS int64
	i, j := 0, 0
	for k, at := range edges[:len(edges)-1] {
		for i < len(statuses) && statuses[i].TSMS <= at {
			status = statuses[i].Status
			i++
		}
		for j < len(checks) && checks[j].TSMS <= at {
			if checks[j].Trigger != 3 {
				coveredUntil = max(coveredUntil, coverageEnd(checks[j]))
			}
			j++
		}
		ms := edges[k+1] - at
		switch {
		case at < created:
			unknownMS += ms
		case status == paused:
			pausedMS += ms
		case status == unknown || coveredUntil <= at:
			unknownMS += ms
		case status == down && windows.Overlap(covered, at, at+1) > 0:
			maintMS += ms
		case status == down:
			downMS += ms
		}
	}
	h.DownS, h.PausedS, h.UnknownS, h.MaintS = downMS/1000, pausedMS/1000, unknownMS/1000, maintMS/1000
	h.Checks = len(latencies)
	if h.Checks > 0 {
		slices.Sort(latencies)
		h.AvgMS = totalMS / int64(h.Checks)
		h.P95MS = latencies[(95*h.Checks+99)/100-1]
		h.MaxMS = latencies[h.Checks-1]
		h.Hist = histOf(latencies)
	}
	return h
}

func coverageEnd(check Check) int64 {
	return check.TSMS + int64(check.IntervalS)*2000
}

func computeHour(ctx context.Context, q db.Querier, ws string, site Site, start, end time.Time, covered []windows.Span) (Hour, error) {
	status, err := statusWindow(ctx, q, ws, site.ID, start.UnixMilli(), end.UnixMilli())
	if err != nil {
		return Hour{}, err
	}
	checks, err := coverageChecks(ctx, q, ws, site.ID, start, end)
	if err != nil {
		return Hour{}, err
	}
	return summarizeHour(start, end, site.Created, status, checks, covered), nil
}

func hoursFor(ctx context.Context, q db.Querier, ws string, items []Site, start, now time.Time) (map[string][]Hour, error) {
	result := make(map[string][]Hour, len(items))
	if len(items) == 0 {
		return result, nil
	}
	ids := make([]string, 0, len(items))
	for _, site := range items {
		ids = append(ids, site.ID)
	}
	// A rollup may commit between the reads. Fetch its watermark first so a newer row still wins.
	mark, err := rollupWatermark(ctx, q, now.Truncate(time.Hour).Add(-3*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	rows, err := storedHours(ctx, q, ws, ids, start, now)
	if err != nil {
		return nil, err
	}
	saved := make(map[string]map[int64]Hour, len(items))
	for _, row := range rows {
		if saved[row.id] == nil {
			saved[row.id] = make(map[int64]Hour)
		}
		saved[row.id][row.TS] = row.Hour
	}
	// Only the hours not rolled up yet are computed here, at most the current one and the two before it.
	cover, err := windows.CoverOf(ctx, q, ws, windows.Site, now.Truncate(time.Hour).Add(-2*time.Hour).UnixMilli(), now.UnixMilli())
	if err != nil {
		return nil, err
	}
	for _, site := range items {
		hours, err := fillHours(ctx, q, ws, site, start, now, mark, saved[site.ID], cover.For(site.ID))
		if err != nil {
			return nil, err
		}
		result[site.ID] = hours
	}
	return result, nil
}

func fillHours(ctx context.Context, q db.Querier, ws string, site Site, start, now time.Time, watermark int64, saved map[int64]Hour, covered []windows.Span) ([]Hour, error) {
	var hours []Hour
	oldestLive := now.Truncate(time.Hour).Add(-2 * time.Hour)
	for at := start; at.Before(now); at = at.Add(time.Hour) {
		h, ok := saved[at.Unix()]
		if !ok {
			end := minTime(at.Add(time.Hour), now)
			h = Hour{TS: at.Unix(), UnknownS: int64(end.Sub(at) / time.Second)}
			if !at.Before(oldestLive) && at.UnixMilli() > watermark && site.Created < end.UnixMilli() {
				var err error
				h, err = computeHour(ctx, q, ws, site, at, end, covered)
				if err != nil {
					return nil, err
				}
			}
		}
		hours = append(hours, h)
	}
	return hours, nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// Uptime contains the four fixed uptime windows and the requested UTC days.
type Uptime struct {
	Windows map[string]*float64       `json:"uptime_pct"`
	Latency map[string]*WindowLatency `json:"latency"`
	Days    []UptimeDay               `json:"days"`
}

// WindowLatency summarizes the latency of one window's scheduled checks (S2-UP-6).
type WindowLatency struct {
	AvgMS    int64   `json:"avg_ms"`
	P50MS    *int64  `json:"p50_ms"`
	P95MS    *int64  `json:"p95_ms"`
	P99MS    *int64  `json:"p99_ms"`
	Coverage float64 `json:"coverage"`
}

// UptimeDay summarizes one UTC calendar day.
type UptimeDay struct {
	Day     string   `json:"day"`
	Pct     *float64 `json:"pct"`
	AvgMS   *int64   `json:"avg_ms"`
	Partial bool     `json:"partial"`
	MaintS  int64    `json:"maintenance_s"`
}

type uptimeTotals struct {
	known, paused, down, maint, latency, checks int64
}

func (t *uptimeTotals) add(h Hour, now time.Time) {
	seconds := min(int64(hourS), now.Unix()-h.TS)
	t.known += seconds - h.PausedS - h.UnknownS - h.MaintS
	t.maint += h.MaintS
	t.down += h.DownS
	t.paused += h.PausedS
	t.latency += h.AvgMS * int64(h.Checks)
	t.checks += int64(h.Checks)
}

func (t uptimeTotals) pct() *float64 {
	return uptimeShare(t.down, t.known)
}

// uptimeShare is the share of known time that was not down, rounded down to four places, so that downtime never reads
// as 100 percent (S2-UP-3). A site's page, its status page and its reports show the same figure.
func uptimeShare(down, known int64) *float64 {
	if known <= 0 {
		return nil
	}
	value := float64(max(0, known-down)*10000/known) / 10000
	return &value
}

func (t uptimeTotals) avg() *int64 {
	if t.checks == 0 {
		return nil
	}
	avg := t.latency / t.checks
	return &avg
}

func windowHours(hours []Hour, now time.Time, size time.Duration) []Hour {
	from := now.Truncate(time.Hour).Add(time.Hour - size).Unix()
	i, _ := slices.BinarySearchFunc(hours, from, func(h Hour, ts int64) int { return cmp.Compare(h.TS, ts) })
	return hours[i:]
}

func hourWindow(hours []Hour, now time.Time, size time.Duration) uptimeTotals {
	var total uptimeTotals
	for _, h := range windowHours(hours, now, size) {
		total.add(h, now)
	}
	return total
}

func windowLatency(hours []Hour, now time.Time, size time.Duration) *WindowLatency {
	var total uptimeTotals
	var hist histogram
	var covered int64
	for _, h := range windowHours(hours, now, size) {
		total.add(h, now)
		if h.Hist != nil && hist.merge(h.Hist) == nil {
			covered += int64(h.Checks)
		}
	}
	if total.checks == 0 {
		return nil
	}
	return &WindowLatency{
		AvgMS: *total.avg(), P50MS: hist.quantile(0.5), P95MS: hist.quantile(0.95), P99MS: hist.quantile(0.99),
		Coverage: math.Round(float64(covered)/float64(total.checks)*100) / 100,
	}
}

var uptimeWindows = map[string]time.Duration{
	"h24": 24 * time.Hour, "d7": 7 * 24 * time.Hour, "d30": 30 * 24 * time.Hour, "d90": 90 * 24 * time.Hour,
}

func summarizeUptime(hours []Hour, now time.Time, count int) Uptime {
	out := Uptime{
		Windows: make(map[string]*float64, len(uptimeWindows)),
		Latency: make(map[string]*WindowLatency, len(uptimeWindows)),
	}
	for key, size := range uptimeWindows {
		out.Windows[key] = hourWindow(hours, now, size).pct()
		out.Latency[key] = windowLatency(hours, now, size)
	}
	out.Days = uptimeDays(hours, now, count)
	return out
}

// uptimeDays summarizes the last count UTC days, today last.
func uptimeDays(hours []Hour, now time.Time, count int) []UptimeDay {
	byDay := make(map[int64]uptimeTotals, count)
	for _, h := range hours {
		day := time.Unix(h.TS, 0).UTC().Truncate(24 * time.Hour).Unix()
		total := byDay[day]
		total.add(h, now)
		byDay[day] = total
	}
	days := make([]UptimeDay, 0, count)
	today := now.UTC().Truncate(24 * time.Hour)
	for i := count - 1; i >= 0; i-- {
		day := today.AddDate(0, 0, -i)
		t := byDay[day.Unix()]
		days = append(days, UptimeDay{
			Day: day.Format(time.DateOnly), Pct: t.pct(), AvgMS: t.avg(),
			Partial: t.paused+t.maint < 86400 && t.known*2 < 86400-t.paused-t.maint, MaintS: t.maint,
		})
	}
	return days
}
