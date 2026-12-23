package hostmetrics

import (
	"context"
	"database/sql"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func mergeDiskMinute(ctx context.Context, tx *db.Tx, scope serverScope, row diskRow) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO disk_metrics_1m (server_id,"+diskFields+diskValues+`
ON CONFLICT (server_id,ts,mount) DO UPDATE SET
 used_sum=used_sum+excluded.used_sum,
 avail_sum=avail_sum+excluded.avail_sum,
 total_max=max(total_max,excluded.total_max),
 pct_max=max(pct_max,excluded.pct_max),
 inodes_pct_max=CASE
   WHEN inodes_pct_max IS NULL THEN excluded.inodes_pct_max
   WHEN excluded.inodes_pct_max IS NULL THEN inodes_pct_max
   ELSE max(inodes_pct_max,excluded.inodes_pct_max)
 END,
 n=n+excluded.n`,
		scope.id, row.ts, row.mount, row.usedSum, row.availSum, row.totalMax, row.pctMax, row.inodesPctMax, row.n, scope.id, scope.workspace)
	return err
}

// mergeTempMinute adds a sensor's readings to its minute row; the order of the samples does not matter (S3-ROL-7).
func mergeTempMinute(ctx context.Context, tx *db.Tx, scope serverScope, row tempRow) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO temp_metrics_1m (server_id,"+tempFields+") SELECT ?,?,?,?,?,?,? WHERE "+serverExists+`
ON CONFLICT (server_id,ts,sensor) DO UPDATE SET
 temp_sum=temp_sum+excluded.temp_sum,
 temp_max=max(temp_max,excluded.temp_max),
 n=n+excluded.n`,
		scope.id, row.ts, row.sensor, row.kind, row.sum, row.max, row.n, scope.id, scope.workspace)
	return err
}

func readServerIdentity(ctx context.Context, q db.Querier, scope serverScope) (string, string, error) {
	var name, slug string
	err := q.QueryRowContext(ctx, `SELECT s.name,w.slug FROM servers s JOIN workspaces w ON w.id=s.workspace_id
WHERE s.id=? AND s.workspace_id=?`, scope.id, scope.workspace).Scan(&name, &slug)
	return name, slug, err
}

func findServerScope(ctx context.Context, q db.Querier, id string) (serverScope, error) {
	scope := serverScope{id: id}
	err := q.QueryRowContext(ctx, "SELECT workspace_id FROM servers WHERE id=?", id).Scan(&scope.workspace)
	return scope, err
}

func readCores(ctx context.Context, q db.Querier, scope serverScope) (int, error) {
	var cores int
	err := q.QueryRowContext(ctx, `SELECT coalesce(cast(json_extract(host_info,'$.cores') as integer),1) FROM servers WHERE id=? AND workspace_id=?`,
		scope.id, scope.workspace).Scan(&cores)
	return max(1, cores), err
}

func deleteContainer(ctx context.Context, tx *db.Tx, scope serverScope, name string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM server_containers WHERE server_id=? AND name=? AND `+serverExists, scope.id, name, scope.id, scope.workspace)
	return err
}

func deleteContainers(ctx context.Context, tx *db.Tx, scope serverScope) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM server_containers WHERE server_id=? AND `+serverExists, scope.id, scope.id, scope.workspace)
	return err
}

// sampleCrowded reports whether another stored sample of the server is less than interval − 1 s away from ts
// (S3-ING-8); a sample with the same ts is left to the duplicate check. A sample on the interval grid is never
// crowded: grid samples are a whole interval apart, and the agent's first sample after a start is off the grid.
func sampleCrowded(ctx context.Context, q db.Querier, scope serverScope, ts int64, interval int) (bool, error) {
	if interval > 0 && ts%int64(interval) == 0 {
		return false, nil
	}
	gap := int64(interval - 1)
	var crowded bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM metrics_raw WHERE server_id=? AND ts>? AND ts<? AND ts<>?)",
		scope.id, ts-gap, ts+gap, ts).Scan(&crowded)
	return crowded, err
}

var trackedNameReads = [...]string{
	trackedMount:  "SELECT DISTINCT mount FROM disk_metrics_1m WHERE server_id=?",
	trackedSensor: "SELECT DISTINCT sensor FROM temp_metrics_1m WHERE server_id=?",
}

func readTrackedNames(ctx context.Context, q db.Querier, kind trackedKind, id string) ([]string, error) {
	return readRows(ctx, q, trackedNameReads[kind], func(rows *sql.Rows) (string, error) {
		var name string
		err := rows.Scan(&name)
		return name, err
	}, id)
}
