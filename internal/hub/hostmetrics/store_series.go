package hostmetrics

import (
	"context"
	"database/sql"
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

type sparkPoint struct {
	ts  int64
	cpu *float64
}

const sparkSQL = `SELECT ts,cpu FROM metrics_1m` + bucketWhere + ` ORDER BY ts`

func readSparkline(ctx context.Context, q db.Querier, scope serverScope, from, to int64) ([]sparkPoint, error) {
	return readRows(ctx, q, sparkSQL, func(rs *sql.Rows) (sparkPoint, error) {
		var p sparkPoint
		err := rs.Scan(&p.ts, &p.cpu)
		return p, err
	}, scope.id, from, to, scope.id, scope.workspace)
}
