package sites

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	hourS           = 3600
	historyLookback = 48 * time.Hour
)

var errRollupLag = fmt.Errorf("site rollup behind: %w", db.ErrBusy)

func summarizeHour(start, end time.Time, created int64, statuses []StatusRow, checks []Check) Hour {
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
	var coveredUntil, unknownMS, pausedMS, downMS int64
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
		case status == down:
			downMS += ms
		}
	}
	h.DownS, h.PausedS, h.UnknownS = downMS/1000, pausedMS/1000, unknownMS/1000
	h.Checks = len(latencies)
	if h.Checks > 0 {
		slices.Sort(latencies)
		h.AvgMS = totalMS / int64(h.Checks)
		h.P95MS = latencies[(95*h.Checks+99)/100-1]
		h.MaxMS = latencies[h.Checks-1]
	}
	return h
}

func coverageEnd(check Check) int64 {
	return check.TSMS + int64(check.IntervalS)*2000
}

func computeHour(ctx context.Context, q db.Querier, ws string, site Site, start, end time.Time) (Hour, error) {
	status, err := statusWindow(ctx, q, ws, site.ID, start.UnixMilli(), end.UnixMilli())
	if err != nil {
		return Hour{}, err
	}
	checks, err := collect(ctx, q, checkSelect+
		" AND c.ts_ms>=? AND c.ts_ms<? AND c.trigger<3 AND c.ts_ms+c.interval_s*2000>? ORDER BY c.ts_ms",
		scanCheck, ws, site.ID, start.Add(-historyLookback).UnixMilli(), end.UnixMilli(), start.UnixMilli())
	if err != nil {
		return Hour{}, err
	}
	return summarizeHour(start, end, site.Created, status, checks), nil
}

func statusWindow(ctx context.Context, q db.Querier, ws, id string, start, end int64) ([]StatusRow, error) {
	inside, err := readStatuses(ctx, q, ws, id, start, end)
	if err != nil {
		return nil, err
	}
	var previous StatusRow
	err = q.QueryRowContext(ctx, `SELECT l.ts_ms,l.status FROM site_status_log l JOIN sites s ON s.id=l.site_id
 WHERE s.workspace_id=? AND l.site_id=? AND l.ts_ms<? ORDER BY l.ts_ms DESC LIMIT 1`, ws, id, start).
		Scan(&previous.TSMS, &previous.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return inside, nil
	}
	if err != nil {
		return nil, err
	}
	return append([]StatusRow{previous}, inside...), nil
}

type storedHour struct {
	id string
	Hour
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
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := collect(ctx, q, `SELECT h.site_id,h.ts,h.checks,h.fails,h.avg_ms,h.p95_ms,h.max_ms,h.down_s,h.paused_s,h.unknown_s
 FROM site_checks_1h h JOIN sites s ON s.id=h.site_id
 WHERE s.workspace_id=? AND h.site_id IN (SELECT value FROM json_each(?))
 AND h.ts>=? AND h.ts<=? ORDER BY h.site_id,h.ts`, func(row scanner) (r storedHour, err error) {
		err = row.Scan(&r.id, &r.TS, &r.Checks, &r.Fails, &r.AvgMS, &r.P95MS, &r.MaxMS, &r.DownS, &r.PausedS, &r.UnknownS)
		return r, err
	}, ws, string(encoded), start.Unix(), now.Unix())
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
	current := now.Truncate(time.Hour)
	var mark int64
	err = q.QueryRowContext(ctx, "SELECT watermark_ms FROM maintenance_state WHERE task='sites'").Scan(&mark)
	if errors.Is(err, sql.ErrNoRows) {
		mark = current.Add(-2 * time.Hour).UnixMilli()
	} else if err != nil {
		return nil, err
	}
	for _, site := range items {
		hours, err := fillHours(ctx, q, ws, site, start, now, mark, saved[site.ID])
		if err != nil {
			return nil, err
		}
		result[site.ID] = hours
	}
	return result, nil
}

func fillHours(ctx context.Context, q db.Querier, ws string, site Site, start, now time.Time, watermark int64, saved map[int64]Hour) ([]Hour, error) {
	var hours []Hour
	live := 0
	for at := start; at.Before(now); at = at.Add(time.Hour) {
		h, ok := saved[at.Unix()]
		if !ok {
			end := minTime(at.Add(time.Hour), now)
			h = Hour{TS: at.Unix(), UnknownS: int64(end.Sub(at) / time.Second)}
			if at.UnixMilli() > watermark && site.Created < end.UnixMilli() {
				if live == 2 {
					return nil, errRollupLag
				}
				var err error
				h, err = computeHour(ctx, q, ws, site, at, end)
				if err != nil {
					return nil, err
				}
				live++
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
	Windows map[string]*float64 `json:"uptime_pct"`
	Days    []UptimeDay         `json:"days"`
}

// UptimeDay summarizes one UTC calendar day.
type UptimeDay struct {
	Day     string   `json:"day"`
	Pct     *float64 `json:"pct"`
	AvgMS   *int64   `json:"avg_ms"`
	Partial bool     `json:"partial"`
}

type uptimeTotals struct {
	known, paused, down, latency, checks int64
}

func (t *uptimeTotals) add(h Hour, now time.Time) {
	seconds := min(int64(hourS), now.Unix()-h.TS)
	t.known += seconds - h.PausedS - h.UnknownS
	t.down += h.DownS
	t.paused += h.PausedS
	t.latency += h.AvgMS * int64(h.Checks)
	t.checks += int64(h.Checks)
}

func (t uptimeTotals) pct() *float64 {
	if t.known == 0 {
		return nil
	}
	value := math.Round((1-float64(t.down)/float64(t.known))*10000) / 10000
	return &value
}

func hourWindow(hours []Hour, now time.Time, size time.Duration) *float64 {
	from := now.Truncate(time.Hour).Add(time.Hour - size).Unix()
	var total uptimeTotals
	for _, h := range hours {
		if h.TS >= from {
			total.add(h, now)
		}
	}
	return total.pct()
}

func summarizeUptime(hours []Hour, now time.Time, count int) Uptime {
	out := Uptime{Windows: map[string]*float64{
		"h24": hourWindow(hours, now, 24*time.Hour),
		"d7":  hourWindow(hours, now, 7*24*time.Hour),
		"d30": hourWindow(hours, now, 30*24*time.Hour),
		"d90": hourWindow(hours, now, 90*24*time.Hour),
	}, Days: make([]UptimeDay, 0, count)}
	byDay := make(map[int64]uptimeTotals, count)
	for _, h := range hours {
		day := time.Unix(h.TS, 0).UTC().Truncate(24 * time.Hour).Unix()
		total := byDay[day]
		total.add(h, now)
		byDay[day] = total
	}
	today := now.UTC().Truncate(24 * time.Hour)
	for i := count - 1; i >= 0; i-- {
		day := today.AddDate(0, 0, -i)
		t := byDay[day.Unix()]
		outDay := UptimeDay{Day: day.Format(time.DateOnly), Pct: t.pct(), Partial: t.paused != 86400 && t.known*2 < 86400-t.paused}
		if t.checks > 0 {
			avg := t.latency / t.checks
			outDay.AvgMS = &avg
		}
		out.Days = append(out.Days, outDay)
	}
	return out
}
