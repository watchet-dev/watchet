package hostmetrics

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func allServerScopes(ctx context.Context, q db.Querier) ([]serverScope, error) {
	return readRows(ctx, q, `SELECT id,workspace_id FROM servers ORDER BY id`, func(r *sql.Rows) (serverScope, error) {
		var scope serverScope
		err := r.Scan(&scope.id, &scope.workspace)
		return scope, err
	})
}

func firstRawStamp(ctx context.Context, q db.Querier, scopes []serverScope, from int64) (*int64, error) {
	var first *int64
	for _, scope := range scopes {
		var ts *int64
		if err := q.QueryRowContext(ctx, `SELECT min(ts) FROM metrics_raw WHERE server_id=? AND ts>=?`, scope.id, from).Scan(&ts); err != nil {
			return nil, err
		}
		if ts != nil && (first == nil || *ts < *first) {
			first = ts
		}
	}
	return first, nil
}

const minuteRangeSQL = `SELECT ts-ts%60,count(*) FROM metrics_raw WHERE server_id=? AND ts>=? AND ts<? GROUP BY ts/60`

// countRawMinutes counts raw rows per minute in windows of 1, 2, 4… minutes and stops once the
// counted rows exceed maxRangeRows, so a dense catch-up does not count all 60 minutes in every
// transaction (S3-ROL-3). It returns the number of minutes counted.
func countRawMinutes(ctx context.Context, tx *db.Tx, scopes []serverScope, from int64, counts []int) (int, error) {
	type volume struct {
		minute int64
		count  int
	}
	var done, total int
	for size := 1; done < len(counts) && total <= maxRangeRows; size *= 2 {
		end := min(len(counts), done+size)
		for _, scope := range scopes {
			rows, err := readRows(ctx, tx, minuteRangeSQL, func(r *sql.Rows) (volume, error) {
				var v volume
				err := r.Scan(&v.minute, &v.count)
				return v, err
			}, scope.id, from+60*int64(done), from+60*int64(end))
			if err != nil {
				return 0, err
			}
			for _, v := range rows {
				counts[(v.minute-from)/60] += v.count
				total += v.count
			}
		}
		done = end
	}
	return done, nil
}

const minuteRollupSQL = `INSERT OR REPLACE INTO metrics_1m (server_id,` + rollupFields + `)
SELECT server_id,ts-ts%60,avg(cpu),avg(load1),avg(load5),avg(load15),
 cast(round(avg(mem_used)) as integer),max(mem_total),cast(round(avg(mem_cached)) as integer),
 cast(round(avg(swap_used)) as integer),max(swap_total),avg(net_rx),avg(net_tx),avg(disk_read),avg(disk_write),
 max(uptime_s),max(cpu),max(mem_used),count(*)
FROM metrics_raw WHERE server_id=? AND ts>=? AND ts<? AND ` + serverExists + `
GROUP BY ts/60`

func rollupMinutes(ctx context.Context, tx *db.Tx, scope serverScope, from, to int64) error {
	_, err := tx.ExecContext(ctx, minuteRollupSQL, scope.id, from, to, scope.id, scope.workspace)
	return err
}

const hourRollupSQL = `INSERT OR REPLACE INTO metrics_1h (server_id,` + rollupFields + `)
SELECT ?,?,total(1.0*cpu*n)/sum(iif(cpu IS NULL,0,n)),total(1.0*load1*n)/sum(iif(load1 IS NULL,0,n)),
 total(1.0*load5*n)/sum(iif(load5 IS NULL,0,n)),total(1.0*load15*n)/sum(iif(load15 IS NULL,0,n)),
 cast(round(total(1.0*mem_used*n)/sum(iif(mem_used IS NULL,0,n))) as integer),max(mem_total),
 cast(round(total(1.0*mem_cached*n)/sum(iif(mem_cached IS NULL,0,n))) as integer),
 cast(round(total(1.0*swap_used*n)/sum(iif(swap_used IS NULL,0,n))) as integer),max(swap_total),
 total(1.0*net_rx*n)/sum(iif(net_rx IS NULL,0,n)),total(1.0*net_tx*n)/sum(iif(net_tx IS NULL,0,n)),
 total(1.0*disk_read*n)/sum(iif(disk_read IS NULL,0,n)),total(1.0*disk_write*n)/sum(iif(disk_write IS NULL,0,n)),
 max(uptime_s),max(cpu_max),max(mem_used_max),sum(n)
FROM metrics_1m WHERE server_id=? AND ts>=? AND ts<? AND ` + serverExists + `
HAVING count(*)>0`

const diskHourRollupSQL = `INSERT OR REPLACE INTO disk_metrics_1h (server_id,` + diskFields + `)
SELECT server_id,?,mount,sum(used_sum),sum(avail_sum),max(total_max),max(pct_max),max(inodes_pct_max),sum(n)
FROM disk_metrics_1m WHERE server_id=? AND ts>=? AND ts<? AND ` + serverExists + `
GROUP BY mount`

const tempHourRollupSQL = `INSERT OR REPLACE INTO temp_metrics_1h (server_id,` + tempFields + `)
SELECT server_id,?,sensor,max(kind),sum(temp_sum),max(temp_max),sum(n)
FROM temp_metrics_1m WHERE server_id=? AND ts>=? AND ts<? AND ` + serverExists + `
GROUP BY sensor`

func rollupHour(ctx context.Context, tx *db.Tx, scope serverScope, hour int64) error {
	_, err := tx.ExecContext(ctx, hourRollupSQL, scope.id, hour, scope.id, hour, hour+3600, scope.id, scope.workspace)
	if err != nil {
		return err
	}
	for _, query := range [...]string{diskHourRollupSQL, tempHourRollupSQL, containerHourRollupSQL, fanHourRollupSQL} {
		if _, err := tx.ExecContext(ctx, query, hour, scope.id, hour, hour+3600, scope.id, scope.workspace); err != nil {
			return err
		}
	}
	return nil
}

type dirtyMinute struct {
	scope serverScope
	ts    int64
}

func nextDirty(ctx context.Context, tx *db.Tx) ([]dirtyMinute, error) {
	return readRows(ctx, tx, `SELECT r.server_id,s.workspace_id,r.minute FROM rollup_dirty r
JOIN servers s ON s.id=r.server_id ORDER BY r.server_id,r.minute LIMIT 500`, func(r *sql.Rows) (dirtyMinute, error) {
		var v dirtyMinute
		err := r.Scan(&v.scope.id, &v.scope.workspace, &v.ts)
		return v, err
	})
}

func clearDirty(ctx context.Context, tx *db.Tx, row dirtyMinute) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM rollup_dirty WHERE server_id=? AND minute=? AND `+serverExists,
		row.scope.id, row.ts, row.scope.id, row.scope.workspace)
	return err
}

func metricsWatermark(ctx context.Context, q db.Querier) (int64, error) {
	var mark int64
	err := q.QueryRowContext(ctx, `SELECT watermark_ms FROM maintenance_state WHERE task='metrics'`).Scan(&mark)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return mark / 1000, err
}

func hasDirtyHour(ctx context.Context, q db.Querier, scopes []serverScope, hour int64) (bool, error) {
	for _, scope := range scopes {
		var exists bool
		err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rollup_dirty WHERE server_id=? AND minute>=? AND minute<?)`,
			scope.id, hour, hour+3600).Scan(&exists)
		if err != nil || exists {
			return exists, err
		}
	}
	return false, nil
}

func oldestDirtyMinute(ctx context.Context, q db.Querier) (*int64, error) {
	var minute *int64
	err := q.QueryRowContext(ctx, `SELECT min(minute) FROM rollup_dirty`).Scan(&minute)
	return minute, err
}

func hasOnlineServers(ctx context.Context, q db.Querier) (bool, error) {
	var online bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM servers WHERE status='online')`).Scan(&online)
	return online, err
}
