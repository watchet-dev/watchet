//go:build storagetest || seedmetrics

package hostmetrics

import (
	"context"
	"fmt"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const SeedServerCount = 10

// SeedRetention creates ten synthetic servers and fills each tier at the
// default retention, ending at the given minute and hour watermarks.
func SeedRetention(ctx context.Context, d *db.DB, workspace string, now time.Time, progress func(string)) error {
	minuteEnd := now.UTC().Add(-2 * time.Minute).Truncate(time.Minute).Unix()
	hourEnd := now.UTC().Truncate(time.Hour).Add(-time.Hour)
	return d.WriteLow(ctx, func(tx *db.Tx) error {
		first := ""
		for server := range SeedServerCount {
			scope := serverScope{workspace: workspace, id: fmt.Sprintf("seedmetrics%015d", server)}
			progress(scope.id)
			if _, err := tx.ExecContext(ctx, `INSERT INTO servers(id,workspace_id,name,created,updated) VALUES(?,?,?,?,?)`,
				scope.id, workspace, fmt.Sprintf("Metrics fixture %02d", server+1), now.UnixMilli(), now.UnixMilli()); err != nil {
				return err
			}
			if first != "" {
				if err := copySeedMetrics(ctx, tx, first, scope.id); err != nil {
					return err
				}
				continue
			}
			first = scope.id
			if err := seedServerMetrics(ctx, tx, scope, now.Unix(), minuteEnd+60, hourEnd.Unix()+3600); err != nil {
				return err
			}
		}
		state, err := readState(ctx, tx)
		if err != nil {
			return err
		}
		state.minuteDone = max(state.minuteDone, minuteEnd)
		if err := saveState(ctx, tx, state); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO maintenance_state(task,watermark_ms) VALUES ('metrics',?)
 ON CONFLICT(task) DO UPDATE SET watermark_ms=max(watermark_ms,excluded.watermark_ms)`, hourEnd.UnixMilli())
		return err
	})
}

func seedServerMetrics(ctx context.Context, tx *db.Tx, scope serverScope, rawEnd, minuteEnd, hourEnd int64) error {
	sample := metricRow{
		cpu: seedPtr(21.25), cpuMax: seedPtr(46.5), load1: seedPtr(1.54), load5: seedPtr(1.23), load15: seedPtr(0.77),
		memUsed: seedPtr(int64(2158248752)), memUsedMax: seedPtr(int64(2983129008)), memTotal: seedPtr(int64(8589934592)),
		memCached: seedPtr(int64(1362115123)), swapUsed: seedPtr(int64(20848123)), swapTotal: seedPtr(int64(1073741824)),
		netRX: seedPtr(30899.76), netTX: seedPtr(9238.2), diskRead: seedPtr(9328.3), diskWrite: seedPtr(28310.1), uptime: seedPtr(int64(143298)),
	}
	for ts := rawEnd - 24*3600; ts < rawEnd; ts += 10 {
		sample.ts = ts
		if _, err := putMetric(ctx, tx, scope, raw, sample); err != nil {
			return err
		}
	}
	for _, tier := range []struct {
		res                 resolution
		step, count, n, end int64
	}{{minute, 60, 7 * 24 * 60, 6, minuteEnd}, {hour, 3600, 365 * 24, 360, hourEnd}} {
		for ts := tier.end - tier.count*tier.step; ts < tier.end; ts += tier.step {
			sample.ts, sample.n = ts, tier.n
			if _, err := putMetric(ctx, tx, scope, tier.res, sample); err != nil {
				return err
			}
			for _, mount := range []string{"/", "/data"} {
				row := diskRow{
					ts: ts, mount: mount, usedSum: 30351988736 * tier.n, availSum: 69077835264 * tier.n,
					totalMax: 100000000000, pctMax: 32.14, inodesPctMax: seedPtr(8.1), n: tier.n,
				}
				if err := putDisk(ctx, tx, scope, tier.res, row); err != nil {
					return err
				}
			}
			for sensor, kind := range map[string]string{"CPU": tempCPU, "nvme0": tempDisk} {
				row := tempRow{ts: ts, sensor: sensor, kind: kind, sum: 51850 * tier.n, max: 57200, n: tier.n}
				if _, err := tx.ExecContext(ctx, seedTemps[tier.res], scope.id, row.ts, row.sensor, row.kind, row.sum, row.max, row.n); err != nil {
					return err
				}
			}
			fan := []any{scope.id, ts, "pwmfan", 1210 * tier.n, 1340, tier.n}
			if _, err := tx.ExecContext(ctx, seedFans[tier.res], fan...); err != nil {
				return err
			}
		}
	}
	return nil
}

var seedFans = [...]string{
	minute: "INSERT INTO fan_metrics_1m (server_id," + fanFields + ") VALUES (?,?,?,?,?,?)",
	hour:   "INSERT INTO fan_metrics_1h (server_id," + fanFields + ") VALUES (?,?,?,?,?,?)",
}

var seedTemps = [...]string{
	minute: "INSERT INTO temp_metrics_1m (server_id," + tempFields + ") VALUES (?,?,?,?,?,?,?)",
	hour:   "INSERT INTO temp_metrics_1h (server_id," + tempFields + ") VALUES (?,?,?,?,?,?,?)",
}

// seedCopies give a server the first server's rows over the columns the store writes: the same volume as writing
// each server through putMetric and putDisk, at a fraction of the time.
var seedCopies = [...]string{
	"INSERT INTO metrics_raw (server_id," + metricFields + ") SELECT ?," + metricFields + " FROM metrics_raw WHERE server_id=?",
	"INSERT INTO metrics_1m (server_id," + rollupFields + ") SELECT ?," + rollupFields + " FROM metrics_1m WHERE server_id=?",
	"INSERT INTO metrics_1h (server_id," + rollupFields + ") SELECT ?," + rollupFields + " FROM metrics_1h WHERE server_id=?",
	"INSERT INTO disk_metrics_1m (server_id," + diskFields + ") SELECT ?," + diskFields + " FROM disk_metrics_1m WHERE server_id=?",
	"INSERT INTO disk_metrics_1h (server_id," + diskFields + ") SELECT ?," + diskFields + " FROM disk_metrics_1h WHERE server_id=?",
	"INSERT INTO temp_metrics_1m (server_id," + tempFields + ") SELECT ?," + tempFields + " FROM temp_metrics_1m WHERE server_id=?",
	"INSERT INTO temp_metrics_1h (server_id," + tempFields + ") SELECT ?," + tempFields + " FROM temp_metrics_1h WHERE server_id=?",
	"INSERT INTO fan_metrics_1m (server_id," + fanFields + ") SELECT ?," + fanFields + " FROM fan_metrics_1m WHERE server_id=?",
	"INSERT INTO fan_metrics_1h (server_id," + fanFields + ") SELECT ?," + fanFields + " FROM fan_metrics_1h WHERE server_id=?",
}

func copySeedMetrics(ctx context.Context, tx *db.Tx, from, to string) error {
	for _, query := range seedCopies {
		if _, err := tx.ExecContext(ctx, query, to, from); err != nil {
			return err
		}
	}
	return nil
}

func seedPtr[T any](value T) *T { return &value }
