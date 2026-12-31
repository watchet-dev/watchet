package sites

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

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

func coverageChecks(ctx context.Context, q db.Querier, ws, id string, start, end time.Time) ([]Check, error) {
	return collect(ctx, q, checkSelect+
		" AND c.ts_ms>=? AND c.ts_ms<? AND c.trigger<3 AND c.ts_ms+c.interval_s*2000>? ORDER BY c.ts_ms",
		scanCheck, ws, id, start.Add(-historyLookback).UnixMilli(), end.UnixMilli(), start.UnixMilli())
}

type storedHour struct {
	id string
	Hour
}

func storedHours(ctx context.Context, q db.Querier, ws string, ids []string, start, now time.Time) ([]storedHour, error) {
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return collect(ctx, q, `SELECT h.site_id,h.ts,h.checks,h.fails,h.avg_ms,h.p95_ms,h.max_ms,h.down_s,h.paused_s,h.unknown_s,h.maint_s,h.hist
 FROM site_checks_1h h JOIN sites s ON s.id=h.site_id
 WHERE s.workspace_id=? AND h.site_id IN (SELECT value FROM json_each(?))
 AND h.ts>=? AND h.ts<=? ORDER BY h.site_id,h.ts`, func(row scanner) (r storedHour, err error) {
		err = row.Scan(&r.id, &r.TS, &r.Checks, &r.Fails, &r.AvgMS, &r.P95MS, &r.MaxMS, &r.DownS, &r.PausedS, &r.UnknownS, &r.MaintS, &r.Hist)
		return r, err
	}, ws, string(encoded), start.Unix(), now.Unix())
}

func rollupWatermark(ctx context.Context, q db.Querier, fallback int64) (int64, error) {
	var mark int64
	err := q.QueryRowContext(ctx, "SELECT watermark_ms FROM maintenance_state WHERE task='sites'").Scan(&mark)
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, nil
	}
	return mark, err
}

func siteRows(ctx context.Context, q db.Querier, ws string) ([]Site, error) {
	selection := strings.Replace(siteSelect, "s.body_sealed,s.headers", "'',''", 1)
	return collect(ctx, q, selection+" ORDER BY s.name,s.id", scanSite, ws)
}

func checkPage(ctx context.Context, q db.Querier, ws, id string, from, to, before int64, limit int) ([]Check, error) {
	return collect(ctx, q, checkSelect+
		" AND c.ts_ms>=? AND c.ts_ms<=? AND c.ts_ms<? ORDER BY c.ts_ms DESC LIMIT ?",
		scanCheck, ws, id, from, to, before, limit)
}

func readLatencyPoints(ctx context.Context, q db.Querier, ws, id string, start, now time.Time, step int) ([]point, error) {
	query := `SELECT c.ts_ms,c.latency_ms FROM site_checks c JOIN sites s ON s.id=c.site_id
 WHERE s.workspace_id=? AND c.site_id=? AND c.ts_ms>=? AND c.ts_ms<=? AND c.trigger<3 ORDER BY c.ts_ms`
	if step == 600 {
		query = `SELECT (c.ts_ms/600000)*600000 AS bucket,SUM(c.latency_ms)/COUNT(*)
 FROM site_checks c JOIN sites s ON s.id=c.site_id
 WHERE s.workspace_id=? AND c.site_id=? AND c.ts_ms>=? AND c.ts_ms<=? AND c.trigger<3 GROUP BY bucket ORDER BY bucket`
	}
	return collect(ctx, q, query, func(row scanner) (p point, err error) {
		err = row.Scan(&p.ts, &p.ms)
		return p, err
	}, ws, id, start.UnixMilli(), now.UnixMilli())
}

// collectTargets reads targets with their warning days.
func collectTargets(ctx context.Context, q db.Querier, where, ws string, args ...any) ([]SSLTarget, error) {
	items, err := collect(ctx, q, targetSelect+where, scanTarget, append([]any{ws}, args...)...)
	if err != nil {
		return nil, err
	}
	return items, readWarnDays(ctx, q, ws, items)
}

func targetPageRows(ctx context.Context, q db.Querier, ws string, filter TargetFilter) ([]SSLTarget, error) {
	return collectTargets(ctx, q, ` AND (COALESCE(not_after_ms,9223372036854775807),host,port)>(?,?,?)
 ORDER BY not_after_ms IS NULL,not_after_ms,host,port`, ws, filter.AfterExpiry, filter.AfterHost, filter.AfterPort)
}

func enabledTargets(ctx context.Context, q db.Querier, ws string) ([]SSLTarget, error) {
	return collectTargets(ctx, q, " AND enabled=1", ws)
}
