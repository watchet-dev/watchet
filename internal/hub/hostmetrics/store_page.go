package hostmetrics

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func pageStatuses(ctx context.Context, q db.Querier, ws string, ids []string) (map[string]string, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := readRows(ctx, q, "SELECT id,status FROM servers WHERE workspace_id=? AND id IN (SELECT value FROM json_each(?))",
		func(rs *sql.Rows) (row [2]string, err error) {
			err = rs.Scan(&row[0], &row[1])
			return row, err
		}, ws, string(list))
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row[0]] = row[1]
	}
	return out, err
}

type pagePoint struct {
	server, metric string
	ts             int64
	value          *float64
}

// pageSQL averages the minutes of each step; the disk is the fullest mount of the step.
const pageSQL = `WITH chosen AS (SELECT id FROM servers WHERE workspace_id=?1 AND id IN (SELECT value FROM json_each(?2))),
 host AS (SELECT server_id,ts/?5*?5 AS step,total(cpu*n)/nullif(total(iif(cpu IS NULL,0,n)),0) AS cpu,
  100.0*total(1.0*mem_used*n)/nullif(total(1.0*mem_total*n),0) AS memory
  FROM metrics_1m WHERE server_id IN chosen AND ts>=?3 AND ts<?4 GROUP BY server_id,step),
 mounts AS (SELECT server_id,ts/?5*?5 AS step,100.0*total(used_sum)/nullif(total(used_sum)+total(avail_sum),0) AS pct
  FROM disk_metrics_1m WHERE server_id IN chosen AND ts>=?3 AND ts<?4 GROUP BY server_id,step,mount)
SELECT server_id,'cpu',step,cpu FROM host UNION ALL SELECT server_id,'memory',step,memory FROM host
 UNION ALL SELECT server_id,'disk',step,max(pct) FROM mounts GROUP BY server_id,step ORDER BY 1,2,3`

func pageLoad(ctx context.Context, q db.Querier, ws string, ids []string, from, to int64) ([]pagePoint, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return readRows(ctx, q, pageSQL, func(rs *sql.Rows) (p pagePoint, err error) {
		err = rs.Scan(&p.server, &p.metric, &p.ts, &p.value)
		return p, err
	}, ws, string(list), from, to, pageStep)
}
