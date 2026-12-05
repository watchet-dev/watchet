//go:build storagetest

package hostmetrics

import (
	"fmt"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS3_DB_5_StoragePages(t *testing.T) {
	d := storeDB(t)
	ctx := t.Context()
	const epoch = int64(1767225600)
	for server := range 10 {
		scope := serverScope{workspace: "one", id: fmt.Sprintf("%026d", server)}
		t.Logf("seeding retention for server %d of 10", server+1)
		if err := d.Write(ctx, func(tx *db.Tx) error {
			if err := addStoreServer(ctx, tx, scope); err != nil {
				return err
			}
			sample := metricRow{
				cpu: ptr(21.25), cpuMax: ptr(46.5), load1: ptr(1.54), load5: ptr(1.23), load15: ptr(0.77),
				memUsed: ptr(int64(2158248752)), memUsedMax: ptr(int64(2983129008)), memTotal: ptr(int64(8589934592)),
				memCached: ptr(int64(1362115123)), swapUsed: ptr(int64(20848123)), swapTotal: ptr(int64(1073741824)),
				netRX: ptr(30899.76), netTX: ptr(9238.2), diskRead: ptr(9328.3), diskWrite: ptr(28310.1), uptime: ptr(int64(143298)),
			}
			for tick := range 24 * 60 * 6 {
				sample.ts = epoch + int64(tick)*10
				if _, err := putMetric(ctx, tx, scope, raw, sample); err != nil {
					return err
				}
			}
			for _, tier := range []struct {
				res            resolution
				step, count, n int64
			}{{minute, 60, 7 * 24 * 60, 6}, {hour, 3600, 365 * 24, 360}} {
				for tick := range tier.count {
					sample.ts, sample.n = epoch+tick*tier.step, tier.n
					if _, err := putMetric(ctx, tx, scope, tier.res, sample); err != nil {
						return err
					}
					for _, mount := range []string{"/", "/data"} {
						row := diskRow{
							ts: sample.ts, mount: mount, usedSum: 30351988736 * tier.n, availSum: 69077835264 * tier.n,
							totalMax: 100000000000, pctMax: 32.14, inodesPctMax: ptr(8.1), n: tier.n,
						}
						if err := putDisk(ctx, tx, scope, tier.res, row); err != nil {
							return err
						}
					}
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	checkRangePlans(t, d.Reader(), fmt.Sprintf("%026d", 0), epoch)
	var rawAndMinute, hourly int64
	for _, table := range []string{"metrics_raw", "metrics_1m", "disk_metrics_1m", "metrics_1h", "disk_metrics_1h"} {
		var pages, size int64
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*),sum(pgsize) FROM dbstat WHERE name=?", table).Scan(&pages, &size); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d pages, %d bytes", table, pages, size)
		switch table {
		case "metrics_1h", "disk_metrics_1h":
			hourly += size
		default:
			rawAndMinute += size
		}
	}
	t.Logf("raw and minute: %d bytes, hourly: %d bytes", rawAndMinute, hourly)
	if rawAndMinute > 80_000_000 || hourly > 50_000_000 {
		t.Fatalf("exceeded storage bounds: raw and minute %d / 80000000 bytes, hourly %d / 50000000 bytes", rawAndMinute, hourly)
	}
}
