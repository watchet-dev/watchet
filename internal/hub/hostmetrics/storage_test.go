//go:build storagetest

package hostmetrics

import (
	"testing"
	"time"
)

func TestS3_DB_5_StoragePages(t *testing.T) {
	d := storeDB(t)
	ctx := t.Context()
	epoch := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := SeedRetention(ctx, d, "one", epoch, func(id string) { t.Logf("seeding %s", id) }); err != nil {
		t.Fatal(err)
	}
	checkRangePlans(t, d.Reader(), "seedmetrics000000000000000", epoch.Add(-time.Hour).Unix())
	var rawAndMinute, hourly int64
	for _, table := range []string{"metrics_raw", "metrics_1m", "disk_metrics_1m", "metrics_1h", "disk_metrics_1h", "temp_metrics_1m", "temp_metrics_1h", "fan_metrics_1m", "fan_metrics_1h"} {
		var pages, size int64
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*),sum(pgsize) FROM dbstat WHERE name=?", table).Scan(&pages, &size); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d pages, %d bytes", table, pages, size)
		switch table {
		case "metrics_1h", "disk_metrics_1h", "temp_metrics_1h", "fan_metrics_1h":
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
