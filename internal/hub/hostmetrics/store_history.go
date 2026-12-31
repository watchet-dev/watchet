package hostmetrics

import (
	"context"
	"database/sql"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const containerSumFields = "ts,container,cpu_sum,cpu_max,cpu_n,mem_sum,mem_max,mem_n"

func mergeContainerMinute(ctx context.Context, tx *db.Tx, scope serverScope, row containerSums) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO container_metrics_1m (server_id,"+containerSumFields+") SELECT ?,?,?,?,?,?,?,?,? WHERE "+serverExists+`
ON CONFLICT (server_id,ts,container) DO UPDATE SET
 cpu_sum=cpu_sum+excluded.cpu_sum,cpu_max=max(cpu_max,excluded.cpu_max),cpu_n=cpu_n+excluded.cpu_n,
 mem_sum=mem_sum+excluded.mem_sum,mem_max=max(mem_max,excluded.mem_max),mem_n=mem_n+excluded.mem_n`,
		scope.id, row.ts, row.container, row.cpuSum, row.cpuMax, row.cpuN, row.memSum, row.memMax, row.memN, scope.id, scope.workspace)
	return err
}

const containerHourRollupSQL = `INSERT OR REPLACE INTO container_metrics_1h (server_id,` + containerSumFields + `)
SELECT server_id,?,container,sum(cpu_sum),max(cpu_max),sum(cpu_n),sum(mem_sum),max(mem_max),sum(mem_n)
FROM container_metrics_1m WHERE server_id=? AND ts>=? AND ts<? AND ` + serverExists + `
GROUP BY container`

type containerBucket struct {
	ts                       int64
	cpu, cpuMax, mem, memMax *float64
}

func containerBucketQuery(table string) string {
	return `SELECT ts/? AS bucket,sum(cpu_sum)/nullif(sum(cpu_n),0),iif(sum(cpu_n)=0,NULL,max(cpu_max)),
 1.0*sum(mem_sum)/nullif(sum(mem_n),0),iif(sum(mem_n)=0,NULL,1.0*max(mem_max))
FROM ` + table + bucketWhere + ` AND container=? GROUP BY bucket ORDER BY bucket`
}

var containerBucketQueries = [3]string{minute: containerBucketQuery("container_metrics_1m"), hour: containerBucketQuery("container_metrics_1h")}

func readContainerBuckets(ctx context.Context, q db.Querier, scope serverScope, name string, axis bucketAxis) ([]containerBucket, error) {
	return readRows(ctx, q, containerBucketQueries[axis.res], func(rows *sql.Rows) (containerBucket, error) {
		var out containerBucket
		err := rows.Scan(&out.ts, &out.cpu, &out.cpuMax, &out.mem, &out.memMax)
		out.ts *= axis.step
		return out, err
	}, axis.step, scope.id, axis.fromSec, axis.toSec, scope.id, scope.workspace, name)
}
