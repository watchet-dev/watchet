// Package hostmetrics stores and reads host observations.
package hostmetrics

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type serverScope struct {
	workspace string
	id        string
}

type serverConfig struct {
	status         string
	statusSinceMS  *int64
	lastSampleMS   *int64
	graceUntilMS   *int64
	dockerEnabled  bool
	dockerRemoved  bool
	dockerHistory  bool
	sampleInterval int
	sendInterval   int
	diskInterval   int
	mountsExclude  string
	nicExclude     string
}

type resolution int

const (
	raw resolution = iota
	minute
	hour
)

type metricRow struct {
	ts                   int64
	cpu, cpuMax          *float64
	load1, load5, load15 *float64
	memUsed, memUsedMax  *int64
	memTotal, memCached  *int64
	swapUsed, swapTotal  *int64
	netRX, netTX         *float64
	diskRead, diskWrite  *float64
	uptime               *int64
	n                    int64
}

type diskRow struct {
	ts           int64
	mount        string
	usedSum      int64
	availSum     int64
	totalMax     int64
	pctMax       float64
	inodesPctMax *float64
	n            int64
}

type containerRow struct {
	name, image, state string
	seenRunning        bool
	downSinceMS        *int64
	updatedMS          int64
}

type metricsState struct {
	minuteDone      int64
	rawPrunedBefore int64
}

const serverExists = "EXISTS (SELECT 1 FROM servers WHERE id=? AND workspace_id=?)"

func readServer(ctx context.Context, q db.Querier, scope serverScope) (serverConfig, error) {
	var row serverConfig
	err := q.QueryRowContext(ctx, `SELECT status,status_since_ms,last_sample_ms,grace_until_ms,
 docker_enabled,docker_alert_removed,docker_history,sample_interval_s,send_interval_s,disk_interval_s,mounts_exclude,nic_exclude
 FROM servers WHERE id=? AND workspace_id=?`, scope.id, scope.workspace).Scan(
		&row.status, &row.statusSinceMS, &row.lastSampleMS, &row.graceUntilMS, &row.dockerEnabled, &row.dockerRemoved, &row.dockerHistory,
		&row.sampleInterval, &row.sendInterval, &row.diskInterval, &row.mountsExclude, &row.nicExclude)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return row, err
}

func setServerStatus(ctx context.Context, tx *db.Tx, scope serverScope, row serverConfig) error {
	result, err := tx.ExecContext(ctx, `UPDATE servers SET status=?,status_since_ms=?,last_sample_ms=?,grace_until_ms=?
 WHERE id=? AND workspace_id=?`, row.status, row.statusSinceMS, row.lastSampleMS, row.graceUntilMS, scope.id, scope.workspace)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}

const (
	metricFields = "ts,cpu,load1,load5,load15,mem_used,mem_total,mem_cached,swap_used,swap_total,net_rx,net_tx,disk_read,disk_write,uptime_s"
	rollupFields = metricFields + ",cpu_max,mem_used_max,n"
	sampleRange  = " WHERE server_id=? AND ts>=? AND ts<? AND " + serverExists + " ORDER BY ts"
)

var metricReads = [...]string{
	raw:    "SELECT " + metricFields + ",NULL,NULL,1 FROM metrics_raw" + sampleRange,
	minute: "SELECT " + rollupFields + " FROM metrics_1m" + sampleRange,
	hour:   "SELECT " + rollupFields + " FROM metrics_1h" + sampleRange,
}

func readMetrics(ctx context.Context, q db.Querier, scope serverScope, res resolution, from, to int64) ([]metricRow, error) {
	return readRows(ctx, q, metricReads[res], func(rows *sql.Rows) (metricRow, error) {
		var row metricRow
		err := rows.Scan(&row.ts, &row.cpu, &row.load1, &row.load5, &row.load15, &row.memUsed, &row.memTotal, &row.memCached,
			&row.swapUsed, &row.swapTotal, &row.netRX, &row.netTX, &row.diskRead, &row.diskWrite, &row.uptime, &row.cpuMax, &row.memUsedMax, &row.n)
		return row, err
	}, scope.id, from, to, scope.id, scope.workspace)
}

const (
	rawValues    = "SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?"
	rollupValues = rawValues + ",?,?,?"
)

var metricWrites = [...]string{
	raw:    "INSERT INTO metrics_raw (server_id," + metricFields + ") " + rawValues + " WHERE " + serverExists + " ON CONFLICT DO NOTHING",
	minute: "INSERT OR REPLACE INTO metrics_1m (server_id," + rollupFields + ") " + rollupValues + " WHERE " + serverExists,
	hour:   "INSERT OR REPLACE INTO metrics_1h (server_id," + rollupFields + ") " + rollupValues + " WHERE " + serverExists,
}

func putMetric(ctx context.Context, tx *db.Tx, scope serverScope, res resolution, row metricRow) (bool, error) {
	args := []any{
		scope.id, row.ts, row.cpu, row.load1, row.load5, row.load15, row.memUsed, row.memTotal, row.memCached,
		row.swapUsed, row.swapTotal, row.netRX, row.netTX, row.diskRead, row.diskWrite, row.uptime,
	}
	if res != raw {
		args = append(args, row.cpuMax, row.memUsedMax, row.n)
	}
	args = append(args, scope.id, scope.workspace)
	result, err := tx.ExecContext(ctx, metricWrites[res], args...)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

const diskFields = "ts,mount,used_sum,avail_sum,total_max,pct_max,inodes_pct_max,n"

var diskReads = [...]string{
	minute: "SELECT " + diskFields + " FROM disk_metrics_1m" + sampleRange + ", mount",
	hour:   "SELECT " + diskFields + " FROM disk_metrics_1h" + sampleRange + ", mount",
}

func readDisks(ctx context.Context, q db.Querier, scope serverScope, res resolution, from, to int64) ([]diskRow, error) {
	return readRows(ctx, q, diskReads[res], func(rows *sql.Rows) (diskRow, error) {
		var row diskRow
		err := rows.Scan(&row.ts, &row.mount, &row.usedSum, &row.availSum, &row.totalMax, &row.pctMax, &row.inodesPctMax, &row.n)
		return row, err
	}, scope.id, from, to, scope.id, scope.workspace)
}

const diskValues = ") SELECT ?,?,?,?,?,?,?,?,? WHERE " + serverExists

var diskWrites = [...]string{
	minute: "INSERT OR REPLACE INTO disk_metrics_1m (server_id," + diskFields + diskValues,
	hour:   "INSERT OR REPLACE INTO disk_metrics_1h (server_id," + diskFields + diskValues,
}

func putDisk(ctx context.Context, tx *db.Tx, scope serverScope, res resolution, row diskRow) error {
	_, err := tx.ExecContext(ctx, diskWrites[res], scope.id, row.ts, row.mount, row.usedSum, row.availSum,
		row.totalMax, row.pctMax, row.inodesPctMax, row.n, scope.id, scope.workspace)
	return err
}

type tempRow struct {
	ts           int64
	sensor, kind string
	// Thousandths of a degree, so that merged sums stay exact.
	sum, max int64
	n        int64
}

const tempFields = "ts,sensor,kind,temp_sum,temp_max,n"

var tempReads = [...]string{
	minute: "SELECT " + tempFields + " FROM temp_metrics_1m" + sampleRange + ", sensor",
	hour:   "SELECT " + tempFields + " FROM temp_metrics_1h" + sampleRange + ", sensor",
}

func readTemps(ctx context.Context, q db.Querier, scope serverScope, res resolution, from, to int64) ([]tempRow, error) {
	return readRows(ctx, q, tempReads[res], func(rows *sql.Rows) (tempRow, error) {
		var row tempRow
		err := rows.Scan(&row.ts, &row.sensor, &row.kind, &row.sum, &row.max, &row.n)
		return row, err
	}, scope.id, from, to, scope.id, scope.workspace)
}

const containerFields = "name,image,state,seen_running,down_since_ms,updated_ms"

// readContainers lists the containers of a server without those that are gone (S3-CTR-7).
func readContainers(ctx context.Context, q db.Querier, scope serverScope) ([]containerRow, error) {
	return readRows(ctx, q, "SELECT "+containerFields+" FROM server_containers WHERE server_id=? AND gone_ms IS NULL AND "+
		serverExists+" ORDER BY state='running' DESC, name", func(rows *sql.Rows) (containerRow, error) {
		var row containerRow
		err := rows.Scan(&row.name, &row.image, &row.state, &row.seenRunning, &row.downSinceMS, &row.updatedMS)
		return row, err
	}, scope.id, scope.id, scope.workspace)
}

func putContainer(ctx context.Context, tx *db.Tx, scope serverScope, row containerRow) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO server_containers (server_id,"+containerFields+
		") SELECT ?,?,?,?,?,?,? WHERE "+serverExists+`
 ON CONFLICT(server_id,name) DO UPDATE SET image=excluded.image,state=excluded.state,seen_running=excluded.seen_running,
 down_since_ms=excluded.down_since_ms,updated_ms=excluded.updated_ms,gone_ms=NULL
 WHERE image IS NOT excluded.image OR state IS NOT excluded.state OR seen_running IS NOT excluded.seen_running
 OR down_since_ms IS NOT excluded.down_since_ms OR gone_ms IS NOT NULL`, scope.id, row.name, row.image, row.state, row.seenRunning, row.downSinceMS,
		row.updatedMS, scope.id, scope.workspace)
	return err
}

func markDirty(ctx context.Context, tx *db.Tx, scope serverScope, ts int64) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO rollup_dirty (server_id,minute) SELECT ?,? WHERE "+serverExists+
		" ON CONFLICT DO NOTHING", scope.id, ts, scope.id, scope.workspace)
	return err
}

func readState(ctx context.Context, q db.Querier) (metricsState, error) {
	var state metricsState
	err := q.QueryRowContext(ctx, "SELECT minute_done,raw_pruned_before FROM metrics_state WHERE id=1").
		Scan(&state.minuteDone, &state.rawPrunedBefore)
	return state, err
}

func saveState(ctx context.Context, tx *db.Tx, state metricsState) error {
	_, err := tx.ExecContext(ctx, "UPDATE metrics_state SET minute_done=?,raw_pruned_before=? WHERE id=1",
		state.minuteDone, state.rawPrunedBefore)
	return err
}

func readRows[T any](ctx context.Context, q db.Querier, stmt string, scan func(*sql.Rows) (T, error), args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}
