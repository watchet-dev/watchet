package hostmetrics

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS3_API_4_S3_API_5_S3_API_6_TierAndBuckets(t *testing.T) {
	_, s, _, c := fixtureIngest(t, false)
	now := c.Now().UnixMilli()
	hourMS := time.Hour.Milliseconds()
	for _, test := range []struct {
		from, to int64
		disk     bool
		want     string
	}{
		{now - 6*hourMS, now, false, "raw"},
		{now - 6*hourMS - 1, now, false, "1m"},
		{now - 7*24*hourMS, now, false, "1m"},
		{now - 7*24*hourMS - 1, now, false, "1h"},
		{now - 6*hourMS, now, true, "1m"},
	} {
		got, err := s.selectTier(t.Context(), SeriesQuery{From: test.from, To: test.to, Res: "auto"}, test.disk)
		if err != nil || got.label() != test.want {
			t.Fatal(test, got, err)
		}
	}
	const step = 10
	if got := bucketSize(1, step*1000*1000+1, step); got != 20 {
		t.Fatal(got)
	}
	if got := bucketSize(0, step*1000*1000, step); got != 10 {
		t.Fatal(got)
	}
	if got := bucketSize(now-30*24*hourMS, now, step); got != 2600 {
		t.Fatal(got)
	}
}

func TestS3_API_3_S3_API_6_S3_API_8_S3_API_10_LatestAndLaggedSeries(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	first := c.Now().Add(-10 * time.Minute).Truncate(time.Minute).Unix()
	latest, err := s.Latest(ctx, scope.workspace, scope.id)
	if err != nil || latest.Sample != nil || latest.Status != "pending" {
		t.Fatal(latest, err)
	}
	if _, err := s.Latest(ctx, "foreign", scope.id); !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for _, ts := range []int64{first, first + 240, first + 300} {
			if _, err := putMetric(tx.Context(), tx, scope, minute, metricRow{ts: ts, cpu: ptr(float64(ts - first)), n: 2}); err != nil {
				return err
			}
		}
		return saveState(tx.Context(), tx, metricsState{minuteDone: first + 240})
	}); err != nil {
		t.Fatal(err)
	}
	series, err := s.Series(ctx, scope.workspace, scope.id, SeriesQuery{From: (first - 300) * 1000, To: c.Now().UnixMilli(), Res: "1m", Fields: []string{"cpu"}})
	if err != nil || len(series.TSMS) != 3 || series.TSMS[0] != first*1000 || series.TSMS[1] != (first+60)*1000 ||
		series.TSMS[2] != (first+240)*1000 || series.Series["cpu"][1] != nil {
		t.Fatal(series, err)
	}
	sparks, err := s.Sparklines(ctx, scope.workspace, []string{scope.id, scope.id}, 60)
	if err != nil || len(sparks) != 1 || len(sparks[scope.id].TSMS) != 2 {
		t.Fatal(sparks, err)
	}
	if _, err := s.Sparklines(ctx, scope.workspace, []string{scope.id, "missing"}, 60); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("an unknown id among known ones must be not found:", err)
	}
}

func TestS3_LAT_1_PartialDiskListIsShown(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	for i, tt := range []struct {
		obs  sample
		want bool
	}{
		{sample{disks: []observedDisk{}, partial: true}, true},
		{sample{}, true}, // between two disk ticks the last list counts
		{sample{disks: []observedDisk{}}, false},
	} {
		c.Advance(10 * time.Second)
		tt.obs.ts = c.Now().Unix()
		writeEvaluationFixture(t, d, s, &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{tt.obs}})
		latest, err := s.Latest(t.Context(), "one", "server")
		if err != nil || latest.Partial != tt.want {
			t.Fatalf("step %d: partial = %v, %v", i, latest.Partial, err)
		}
	}
}

func TestS3_API_7_DiskAxisAndNewestMounts(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	m := c.Now().Add(-10 * time.Minute).Truncate(time.Minute).Unix()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for i := range 65 {
			ts := m + 60
			if i == 0 {
				ts = m
			}
			if err := putDisk(tx.Context(), tx, scope, minute, diskRow{ts: ts, mount: fmt.Sprintf("/%02d", i), usedSum: 50, availSum: 50, totalMax: 110, pctMax: 51, n: 1}); err != nil {
				return err
			}
		}
		if err := putDisk(tx.Context(), tx, scope, minute, diskRow{ts: m + 120, mount: "/01", usedSum: 90, availSum: 10, totalMax: 100, pctMax: 90, n: 1}); err != nil {
			return err
		}
		return saveState(tx.Context(), tx, metricsState{minuteDone: m + 120})
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.DiskSeries(ctx, scope.workspace, scope.id, SeriesQuery{From: m*1000 + 1, To: (m + 180) * 1000, Res: "1m"})
	if err != nil || len(got.Mounts) != 64 || len(got.TSMS) != 3 || got.Mounts["/01"].Pct[0] != nil ||
		*got.Mounts["/01"].Pct[2] != 90 || got.Mounts["/02"].Used[2] != nil {
		t.Fatal(got, err)
	}
}

func TestS3_API_1_S3_DSH_1_DashboardAndLive(t *testing.T) {
	d, s, _, _ := fixtureIngest(t, false)
	ctx := t.Context()
	empty, err := s.Live(ctx, "missing")
	if err != nil || empty.Servers == nil || len(empty.Servers) != 0 {
		t.Fatal(empty, err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for _, id := range []string{"up", "down"} {
			if err := addStoreServer(tx.Context(), tx, serverScope{"one", id}); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(tx.Context(), `UPDATE servers SET status=CASE id WHEN 'up' THEN 'online' WHEN 'down' THEN 'offline' ELSE 'pending' END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.dashboardSummary(ctx, "one")
	if err != nil || got.Total != 3 || got.Online != 1 || got.Offline != 1 || got.Pending != 1 ||
		got.Cards[0].ID != "down" || got.Cards[1].ID != "up" {
		t.Fatal(got, err)
	}
}

func TestS3_WIRE_1_ShutdownFlushesQueuedLiveMessage(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ack := make(chan error, 1)
	ts := c.Now().Unix()
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.handleMetrics(t.Context(), session, proto.Envelope{Type: "metrics", Data: sampleJSON(fmt.Sprintf(`{"ts":%d}`, ts))}, func(err error) { ack <- err }); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-ack; err != nil {
		t.Fatal(err)
	}
	rows, err := readMetrics(t.Context(), d.Reader(), serverScope{"one", "server"}, raw, ts, ts+1)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
}

func TestS3_OBS_1_SelfMetrics(t *testing.T) {
	_, s, _, c := fixtureIngest(t, false)
	s.stored.Add(2)
	s.duplicate.Add(3)
	s.skipped.Add(4)
	s.busyLive.Add(5)
	s.busyReplay.Add(6)
	s.task.begin(c.Now(), true)
	c.Advance(3 * time.Second)
	s.task.finish(c.Now(), "deferred")
	var out strings.Builder
	s.WriteMetrics(&out)
	for _, line := range []string{
		`watchet_metrics_samples_total{result="stored"} 2`,
		`watchet_metrics_samples_total{result="duplicate"} 3`,
		`watchet_metrics_samples_total{result="skipped"} 4`,
		`watchet_metrics_busy_total{queue="live"} 5`,
		`watchet_metrics_busy_total{queue="replay"} 6`,
		`watchet_metrics_rollup_lag_seconds `,
		`watchet_servers{status="pending"} 1`,
		fmt.Sprintf("watchet_metrics_task_started_ms %d", c.Now().Add(-3*time.Second).UnixMilli()),
		`watchet_metrics_task_seconds 3`,
		`watchet_metrics_task_result{result="deferred"} 1`,
		`watchet_metrics_task_result{result="ok"} 0`,
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("missing %s in %s", line, out.String())
		}
	}
}
