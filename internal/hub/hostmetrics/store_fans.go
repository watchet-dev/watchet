package hostmetrics

import (
	"context"
	"database/sql"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type fanRow struct {
	ts          int64
	fan         string
	sum, max, n int64
}

const fanFields = "ts,fan,rpm_sum,rpm_max,n"

// mergeFanMinute adds a fan's readings to its minute row; the order of the samples does not matter (S25-FAN-3).
func mergeFanMinute(ctx context.Context, tx *db.Tx, scope serverScope, row fanRow) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO fan_metrics_1m (server_id,"+fanFields+") SELECT ?,?,?,?,?,? WHERE "+serverExists+`
ON CONFLICT (server_id,ts,fan) DO UPDATE SET
 rpm_sum=rpm_sum+excluded.rpm_sum,
 rpm_max=max(rpm_max,excluded.rpm_max),
 n=n+excluded.n`,
		scope.id, row.ts, row.fan, row.sum, row.max, row.n, scope.id, scope.workspace)
	return err
}

const fanHourRollupSQL = `INSERT OR REPLACE INTO fan_metrics_1h (server_id,` + fanFields + `)
SELECT server_id,?,fan,sum(rpm_sum),max(rpm_max),sum(n)
FROM fan_metrics_1m WHERE server_id=? AND ts>=? AND ts<? AND ` + serverExists + `
GROUP BY fan`

type fanBucket struct {
	bucket   int64
	fan      string
	avg, max float64
}

func fanBucketQuery(table string) string {
	return `WITH newest AS (SELECT fan FROM ` + table + bucketWhere + ` GROUP BY fan ORDER BY max(ts) DESC,fan LIMIT 64)
SELECT ts/? AS bucket,fan,1.0*sum(rpm_sum)/sum(n),1.0*max(rpm_max) FROM ` + table + bucketWhere + `
 AND fan IN (SELECT fan FROM newest) GROUP BY bucket,fan ORDER BY fan,bucket`
}

var fanBucketQueries = [3]string{minute: fanBucketQuery("fan_metrics_1m"), hour: fanBucketQuery("fan_metrics_1h")}

func readFanBuckets(ctx context.Context, q db.Querier, scope serverScope, axis bucketAxis) ([]fanBucket, error) {
	return readRows(ctx, q, fanBucketQueries[axis.res], func(rows *sql.Rows) (fanBucket, error) {
		var out fanBucket
		err := rows.Scan(&out.bucket, &out.fan, &out.avg, &out.max)
		return out, err
	}, scope.id, axis.fromSec, axis.toSec, scope.id, scope.workspace, axis.step, scope.id, axis.fromSec, axis.toSec, scope.id, scope.workspace)
}
