package sites

import (
	"context"
	"encoding/json"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

type siteTotals struct {
	id string
	uptimeTotals
}

// sumHours adds up the stored hours of [from, to) by site.
func sumHours(ctx context.Context, q db.Querier, ws string, ids []string, from, to time.Time) (map[string]uptimeTotals, error) {
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := collect(ctx, q, `SELECT h.site_id,sum(3600-h.paused_s-h.unknown_s-h.maint_s),sum(h.paused_s),sum(h.down_s),sum(h.maint_s),
 sum(h.avg_ms*h.checks),sum(h.checks) FROM site_checks_1h h JOIN sites s ON s.id=h.site_id
 WHERE s.workspace_id=? AND h.site_id IN (SELECT value FROM json_each(?)) AND h.ts>=? AND h.ts<? GROUP BY h.site_id`,
		func(row scanner) (t siteTotals, err error) {
			err = row.Scan(&t.id, &t.known, &t.paused, &t.down, &t.maint, &t.latency, &t.checks)
			return t, err
		}, ws, string(encoded), from.Unix(), to.Unix())
	out := make(map[string]uptimeTotals, len(ids))
	for _, row := range rows {
		out[row.id] = row.uptimeTotals
	}
	return out, err
}

type siteSpan struct {
	id string
	windows.Span
}

// downSpans returns when the sites were down in [from, to), cut to it.
func downSpans(ctx context.Context, q db.Querier, ws string, ids []string, from, to int64) (map[string][]windows.Span, error) {
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := collect(ctx, q, `SELECT site_id,max(ts_ms,?3),min(until,?4) FROM (
 SELECT l.site_id,l.ts_ms,l.status,lead(l.ts_ms,1,?4) OVER (PARTITION BY l.site_id ORDER BY l.ts_ms) AS until
 FROM site_status_log l JOIN sites s ON s.id=l.site_id WHERE s.workspace_id=?1 AND l.site_id IN (SELECT value FROM json_each(?2)))
 WHERE status='down' AND ts_ms<?4 AND until>?3`,
		func(row scanner) (span siteSpan, err error) {
			err = row.Scan(&span.id, &span.From, &span.To)
			return span, err
		}, ws, string(encoded), from, to)
	out := make(map[string][]windows.Span, len(ids))
	for _, row := range rows {
		out[row.id] = append(out[row.id], row.Span)
	}
	return out, err
}
