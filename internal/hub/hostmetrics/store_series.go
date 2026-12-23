package hostmetrics

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type metricBucket struct {
	ts     int64
	values [16]*float64
}

const bucketWhere = " WHERE server_id=? AND ts>=? AND ts<? AND " + serverExists

var bucketQueries = func() [3]string {
	var selection strings.Builder
	for _, field := range seriesFields {
		selection.WriteByte(',')
		if strings.HasSuffix(field, "_max") {
			selection.WriteString("max(" + field + ")")
		} else {
			selection.WriteString("total(1.0*" + field + "*n)/sum(iif(" + field + " IS NULL,0,n))")
		}
	}
	const beginning = "WITH points AS (SELECT "
	const end = ") SELECT ts/?*? AS bucket"
	const grouping = " FROM points GROUP BY bucket ORDER BY bucket"
	exprs := selection.String()
	return [3]string{
		beginning + metricFields + ",cpu AS cpu_max,mem_used AS mem_used_max,1 AS n FROM metrics_raw" + bucketWhere + end + exprs + grouping,
		beginning + rollupFields + " FROM metrics_1m" + bucketWhere + end + exprs + grouping,
		beginning + rollupFields + " FROM metrics_1h" + bucketWhere + end + exprs + grouping,
	}
}()

func readBuckets(ctx context.Context, q db.Querier, scope serverScope, res resolution, from, to, step int64) ([]metricBucket, error) {
	return readRows(ctx, q, bucketQueries[res], func(rs *sql.Rows) (metricBucket, error) {
		var out metricBucket
		args := make([]any, 1, len(out.values)+1)
		args[0] = &out.ts
		for i := range out.values {
			args = append(args, &out.values[i])
		}
		err := rs.Scan(args...)
		return out, err
	}, scope.id, from, to, scope.id, scope.workspace, step, step)
}

type diskBucket struct {
	ts                       int64
	mount                    string
	used, total, pct, pctMax float64
}

const pickDiskMounts = ` GROUP BY mount ORDER BY max(ts) DESC,mount LIMIT 64),
 buckets AS (SELECT ts/?*? AS bucket,mount,total(used_sum) AS used_bytes,total(avail_sum) AS avail_bytes,
 sum(n) AS samples,max(total_max) AS max_total,max(pct_max) AS max_pct FROM `

const aggregateDisk = ` AND mount IN (SELECT mount FROM newest) GROUP BY bucket,mount)
SELECT bucket,mount,used_bytes/samples,max_total,
 iif(used_bytes+avail_bytes=0,0,100.0*used_bytes/(used_bytes+avail_bytes)),max_pct
 FROM buckets ORDER BY mount,bucket`

var diskBucketQueries = [3]string{
	minute: `WITH newest AS (SELECT mount FROM disk_metrics_1m` + bucketWhere + pickDiskMounts + `disk_metrics_1m` + bucketWhere + aggregateDisk,
	hour:   `WITH newest AS (SELECT mount FROM disk_metrics_1h` + bucketWhere + pickDiskMounts + `disk_metrics_1h` + bucketWhere + aggregateDisk,
}

func readDiskBuckets(ctx context.Context, q db.Querier, scope serverScope, res resolution, from, to, step int64) ([]diskBucket, error) {
	return readRows(ctx, q, diskBucketQueries[res], func(rs *sql.Rows) (diskBucket, error) {
		var out diskBucket
		err := rs.Scan(&out.ts, &out.mount, &out.used, &out.total, &out.pct, &out.pctMax)
		return out, err
	}, scope.id, from, to, scope.id, scope.workspace, step, step, scope.id, from, to, scope.id, scope.workspace)
}

type tempBucket struct {
	ts           int64
	sensor, kind string
	avg, max     float64
}

func tempBucketQuery(table string) string {
	return `WITH newest AS (SELECT sensor FROM ` + table + bucketWhere + ` GROUP BY sensor ORDER BY max(ts) DESC,sensor LIMIT 64)
SELECT ts/?*? AS bucket,sensor,max(kind),1.0*sum(temp_sum)/sum(n)/1000,max(temp_max)/1000.0 FROM ` + table + bucketWhere + `
 AND sensor IN (SELECT sensor FROM newest) GROUP BY bucket,sensor ORDER BY sensor,bucket`
}

var tempBucketQueries = [3]string{minute: tempBucketQuery("temp_metrics_1m"), hour: tempBucketQuery("temp_metrics_1h")}

func readTempBuckets(ctx context.Context, q db.Querier, scope serverScope, res resolution, from, to, step int64) ([]tempBucket, error) {
	return readRows(ctx, q, tempBucketQueries[res], func(rs *sql.Rows) (tempBucket, error) {
		var out tempBucket
		err := rs.Scan(&out.ts, &out.sensor, &out.kind, &out.avg, &out.max)
		return out, err
	}, scope.id, from, to, scope.id, scope.workspace, step, step, scope.id, from, to, scope.id, scope.workspace)
}

type sparkPoint struct {
	ts  int64
	cpu *float64
}

const sparkOwnedSQL = `SELECT count(*) FROM servers WHERE workspace_id=? AND id IN (SELECT value FROM json_each(?))`

const sparkSQL = `SELECT server_id,ts,cpu FROM metrics_1m
 WHERE server_id IN (SELECT id FROM servers WHERE workspace_id=? AND id IN (SELECT value FROM json_each(?)))
 AND ts>=? AND ts<? ORDER BY server_id,ts`

// readSparklines returns the minute CPU averages of distinct server ids in one query, or db.ErrNotFound
// when any id is not a server of the workspace (S3-API-2).
func readSparklines(ctx context.Context, q db.Querier, workspace string, ids []string, from, to int64) (map[string][]sparkPoint, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	var owned int
	if err := q.QueryRowContext(ctx, sparkOwnedSQL, workspace, string(list)).Scan(&owned); err != nil {
		return nil, err
	}
	if owned != len(ids) {
		return nil, db.ErrNotFound
	}
	type point struct {
		id string
		sparkPoint
	}
	rows, err := readRows(ctx, q, sparkSQL, func(rs *sql.Rows) (point, error) {
		var p point
		err := rs.Scan(&p.id, &p.ts, &p.cpu)
		return p, err
	}, workspace, string(list), from, to)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]sparkPoint, len(ids))
	for _, p := range rows {
		out[p.id] = append(out[p.id], p.sparkPoint)
	}
	return out, nil
}
