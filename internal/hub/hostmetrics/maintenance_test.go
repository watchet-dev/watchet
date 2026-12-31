package hostmetrics

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

func TestS3_MNT_2_PruneKeepsRecoverableMinutes(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	m := c.Now().Add(-30 * time.Hour).Truncate(time.Hour).Add(10 * time.Minute).Unix()
	minuteFixture(t, d, scope, metricRow{ts: m - 60}, metricRow{ts: m}, metricRow{ts: m + 60})
	if err := d.Write(ctx, func(tx *db.Tx) error {
		ctx := tx.Context()
		if _, err := tx.ExecContext(ctx, `UPDATE settings SET retention_raw_h=2, retention_1m_d=1 WHERE id='global'`); err != nil {
			return err
		}
		if err := saveState(ctx, tx, metricsState{minuteDone: m + 60}); err != nil {
			return err
		}
		if err := markDirty(ctx, tx, scope, m); err != nil {
			return err
		}
		for _, ts := range []int64{m - 3600, m - 60, m} {
			if _, err := putMetric(ctx, tx, scope, minute, metricRow{ts: ts, n: 1}); err != nil {
				return err
			}
			if err := putDisk(ctx, tx, scope, minute, diskRow{ts: ts, mount: "/", n: 1}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.prune(ctx, c.Now(), c.Now().Add(-time.Hour).Truncate(time.Hour)); err != nil {
		t.Fatal(err)
	}
	state, err := readState(ctx, d.Reader())
	if err != nil || state.rawPrunedBefore != m {
		t.Fatal(state, err)
	}
	raws, err := readMetrics(ctx, d.Reader(), scope, raw, m-3600, m+3600)
	if err != nil || len(raws) != 2 || raws[0].ts != m || raws[1].ts != m+60 {
		t.Fatal(raws, err)
	}
	minutes, err := readMetrics(ctx, d.Reader(), scope, minute, m-3600, m+3600)
	if err != nil || len(minutes) != 2 || minutes[0].ts != m-60 {
		t.Fatal(minutes, err)
	}
	disks, err := readDisks(ctx, d.Reader(), scope, minute, m-3600, m+3600)
	if err != nil || len(disks) != 2 || disks[0].ts != m-60 {
		t.Fatal(disks, err)
	}
}

func TestS3_MNT_3_S3_MNT_4_S25_CH_3_S25_FAN_3_ServerAndWorkspacePurge(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	sv := servers.New(d, c, s.alerts, nil, func() string { return "" }, "")
	if err := sv.RegisterPurge("metrics", s.purgeServer); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		ctx := tx.Context()
		for _, id := range []string{"second", "third"} {
			if err := addStoreServer(ctx, tx, serverScope{"one", id}); err != nil {
				return err
			}
		}
		for _, id := range []string{"server", "second", "third"} {
			scope := serverScope{"one", id}
			for _, res := range []resolution{raw, minute, hour} {
				if _, err := putMetric(ctx, tx, scope, res, metricRow{ts: 3600, n: 1}); err != nil {
					return err
				}
			}
			for _, res := range []resolution{minute, hour} {
				if err := putDisk(ctx, tx, scope, res, diskRow{ts: 3600, mount: "/", n: 1}); err != nil {
					return err
				}
			}
			if err := mergeTempMinute(ctx, tx, scope, tempRow{ts: 3600, sensor: "CPU", kind: tempCPU, sum: 50000, max: 50000, n: 1}); err != nil {
				return err
			}
			if err := mergeContainerMinute(ctx, tx, scope, containerSums{ts: 3600, container: "web", cpuSum: 1, cpuMax: 1, cpuN: 1}); err != nil {
				return err
			}
			if err := mergeFanMinute(ctx, tx, scope, fanRow{ts: 3600, fan: "pwmfan", n: 1}); err != nil {
				return err
			}
			if err := rollupHour(ctx, tx, scope, 3600); err != nil {
				return err
			}
			if err := markDirty(ctx, tx, scope, 3600); err != nil {
				return err
			}
			if err := putContainer(ctx, tx, scope, containerRow{name: "web", state: "running", seenRunning: true}); err != nil {
				return err
			}
			s.latest[id] = latestObservation{sample: metricRow{ts: 3600}}
		}
		return sv.Delete(ctx, tx, "one", "server", "fixture")
	}); err != nil {
		t.Fatal(err)
	}
	if len(s.latest) != 2 {
		t.Fatal(s.latest)
	}
	if err := sv.PurgeWorkspace(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if len(s.latest) != 0 {
		t.Fatal(s.latest)
	}
	for _, table := range []string{"metrics_raw", "metrics_1m", "metrics_1h", "disk_metrics_1m", "disk_metrics_1h", "temp_metrics_1m", "temp_metrics_1h", "container_metrics_1m", "container_metrics_1h", "fan_metrics_1m", "fan_metrics_1h", "server_containers", "rollup_dirty"} {
		var count int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 0 {
			t.Fatal(table, count, err)
		}
	}
}

func TestS3_HLT_1_HealthUsesOnlineServersAndWatermark(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	if err := s.initializeMinutes(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.Advance(11 * time.Minute)
	if err := s.rollupHealth(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `UPDATE servers SET status='online' WHERE id='server'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.rollupHealth(t.Context()); err == nil {
		t.Fatal("lagging online server did not affect health")
	}
	if err := s.processMinutes(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.rollupHealth(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestS3_DB_6_RestoreRestartsTheMinuteLoop(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	m := c.Now().Add(-time.Hour).Truncate(time.Minute).Unix()
	minuteFixture(t, d, scope, metricRow{ts: m + 1}, metricRow{ts: m + 61})
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := rollupMinutes(tx.Context(), tx, scope, m, m+60); err != nil {
			return err
		}
		return saveState(tx.Context(), tx, metricsState{minuteDone: m})
	}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keys, err := secrets.Load(dir, "", "", "", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if err := keys.Check(ctx, d); err != nil {
		t.Fatal(err)
	}
	backup := selfbackup.New(dir, d, keys, c, nil)
	info, err := backup.Create(ctx, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "restore")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := selfbackup.Restore(ctx, target, filepath.Join(dir, "backups", info.Name), keys, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	restored, err := db.Open(ctx, db.Options{Path: filepath.Join(target, "watchet.db"), Clock: c})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := restored.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	resumed := New(restored, c, s.alerts)
	if err := resumed.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := resumed.Stop(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	c.Advance(15 * time.Second)
	deadline := time.Now().Add(time.Second)
	for {
		got, err := readMetrics(ctx, restored.Reader(), scope, minute, m, m+120)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 2 {
			if got[0].ts != m || got[1].ts != m+60 || got[0].n != 1 || got[1].n != 1 {
				t.Fatal(got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("restored minute loop did not catch up")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestS3_ROL_3_RangeUsesPrimaryKey(t *testing.T) {
	d, _, _, _ := fixtureIngest(t, false)
	checkRangePlans(t, d.Reader(), "server", 60)
}

func checkRangePlans(t *testing.T, q db.Querier, id string, from int64) {
	t.Helper()
	to := from + 3600
	for _, test := range []struct {
		query string
		args  []any
	}{
		{minuteRangeSQL, []any{id, from, to}},
		{minuteRollupSQL, []any{id, from, to, id, "one"}},
		{hourRollupSQL, []any{id, from, id, from, to, id, "one"}},
		{diskHourRollupSQL, []any{from, id, from, to, id, "one"}},
		{tempHourRollupSQL, []any{from, id, from, to, id, "one"}},
		{containerHourRollupSQL, []any{from, id, from, to, id, "one"}},
		{fanHourRollupSQL, []any{from, id, from, to, id, "one"}},
		{sparkSQL, []any{"one", `["` + id + `"]`, from, to}},
	} {
		assertRangePlan(t, q, test.query, test.args...)
	}
	for _, query := range bucketQueries {
		assertRangePlan(t, q, query, id, from, to, id, "one", 60, 60)
	}
	for _, query := range diskBucketQueries[minute:] {
		assertRangePlan(t, q, query, id, from, to, id, "one", 60, 60, id, from, to, id, "one")
	}
	for _, query := range tempBucketQueries[minute:] {
		assertRangePlan(t, q, query, id, from, to, id, "one", 60, 60, id, from, to, id, "one")
	}
	for _, query := range fanBucketQueries[minute:] {
		assertRangePlan(t, q, query, id, from, to, id, "one", 60, id, from, to, id, "one")
	}
	for _, query := range containerBucketQueries[minute:] {
		assertRangePlan(t, q, query, 60, id, from, to, id, "one", "web")
	}
	for _, query := range pruneQueries {
		assertRangePlan(t, q, query, id, id, from, to, pruneLimit)
	}
}

func assertRangePlan(t *testing.T, q db.Querier, query string, args ...any) {
	t.Helper()
	rows, err := q.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var details []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, detail := range details {
		if strings.Contains(detail, "SEARCH") && strings.Contains(detail, "PRIMARY KEY") &&
			strings.Contains(detail, "server_id=? AND ts>? AND ts<?") {
			return
		}
	}
	t.Fatalf("no primary-key range in %s: %v", query, details)
}
