package hostmetrics

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func containerRows(t *testing.T, q db.Querier, table string) []containerSums {
	t.Helper()
	rows, err := readRows(t.Context(), q, "SELECT "+containerSumFields+" FROM "+table+" ORDER BY server_id,ts,container",
		func(rows *sql.Rows) (containerSums, error) {
			var row containerSums
			err := rows.Scan(&row.ts, &row.container, &row.cpuSum, &row.cpuMax, &row.cpuN, &row.memSum, &row.memMax, &row.memN)
			return row, err
		})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func setDocker(t *testing.T, d *db.DB, enabled, history bool) {
	t.Helper()
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), "UPDATE servers SET docker_enabled=?,docker_history=? WHERE id='server'", enabled, history)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS25_CH_1_S25_CH_2_ContainerMinutes(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	item := func(containers ...observedContainer) *ingestItem {
		c.Advance(10 * time.Second)
		return &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{
			{metricRow: metricRow{ts: c.Now().Unix()}, docker: &dockerState{State: "ok"}, containers: containers},
		}}
	}
	web := func(cpu *float64, memory *int64) observedContainer {
		return observedContainer{Name: "web", State: "running", CPU: cpu, MemUsed: memory}
	}
	for _, off := range [][2]bool{{true, false}, {false, true}, {false, false}} {
		setDocker(t, d, off[0], off[1])
		writeEvaluationFixture(t, d, s, item(web(ptr(5.0), ptr(int64(5)))))
	}
	if rows := containerRows(t, d.Reader(), "container_metrics_1m"); len(rows) != 0 {
		t.Fatalf("history that is off: %+v", rows)
	}

	setDocker(t, d, true, true)
	c.Advance(50 * time.Second)
	m := minuteStart(c.Now().Unix())
	first := item(web(ptr(10.0), ptr(int64(100))), observedContainer{Name: "job", State: "exited"})
	writeEvaluationFixture(t, d, s, first)
	writeEvaluationFixture(t, d, s, first)
	writeEvaluationFixture(t, d, s, item(web(nil, ptr(int64(200)))))
	want := []containerSums{{ts: m, container: "web", cpuSum: 10, cpuMax: 10, cpuN: 1, memSum: 300, memMax: 200, memN: 2}}
	if rows := containerRows(t, d.Reader(), "container_metrics_1m"); !reflect.DeepEqual(rows, want) {
		t.Fatalf("minute = %+v, want %+v", rows, want)
	}
	writeEvaluationFixture(t, d, s, item(web(ptr(30.0), nil)))
	want = append(want, containerSums{ts: m + 60, container: "web", cpuSum: 30, cpuMax: 30, cpuN: 1})
	if rows := containerRows(t, d.Reader(), "container_metrics_1m"); !reflect.DeepEqual(rows, want) {
		t.Fatalf("next minute = %+v, want %+v", rows, want)
	}
}

func TestS25_CH_2_NoHistoryOnALowDisk(t *testing.T) {
	d, s, session, c := fixtureIngest(t, true)
	setDocker(t, d, true, true)
	writeEvaluationFixture(t, d, s, &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{
		metricRow: metricRow{ts: c.Now().Unix()}, docker: &dockerState{State: "ok"},
		containers: []observedContainer{{Name: "web", State: "running", CPU: ptr(5.0)}},
	}}})
	if latest, err := s.Latest(t.Context(), "one", "server"); err != nil || len(latest.Containers) != 1 {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
	if rows := containerRows(t, d.Reader(), "container_metrics_1m"); len(rows) != 0 {
		t.Fatalf("history on a low disk: %+v", rows)
	}
}

func TestS25_CH_2_ContainersOfOneMinute(t *testing.T) {
	var history containerMinute
	for i := range 2 * maxContainers {
		if name := fmt.Sprint("c", i); history.admit(60, name) != (i < maxContainers) {
			t.Fatalf("container %d of one minute", i)
		}
	}
	copied := history.clone()
	if !history.admit(60, "c0") || !history.admit(120, "new") || history.admit(60, "c0") {
		t.Fatal("a known name, the next minute, or a minute that is over")
	}
	if !copied.admit(60, "c0") || copied.names["new"] {
		t.Fatal("a copy follows the original")
	}
}

func TestS25_CH_3_ContainerTiers(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	h := c.Now().Add(-3 * time.Hour).Truncate(time.Hour).Unix()
	past := func(days int) int64 { return c.Now().AddDate(0, 0, -days).Truncate(time.Hour).Unix() }
	one := func(ts int64, name string) containerSums {
		return containerSums{ts: ts, container: name, cpuSum: 1.5, cpuMax: 1.5, cpuN: 1, memSum: 7, memMax: 7, memN: 1}
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		ctx := tx.Context()
		for _, row := range []containerSums{
			one(h, "db"),
			{ts: h, container: "web", cpuSum: 40, cpuMax: 30, cpuN: 2, memSum: 600, memMax: 300, memN: 3},
			{ts: h + 60, container: "web", memSum: 100, memMax: 100, memN: 1},
			one(past(8), "web"), one(past(31), "web"),
		} {
			if err := mergeContainerMinute(ctx, tx, scope, row); err != nil {
				return err
			}
		}
		for _, hour := range []int64{h, h, past(8), past(31)} {
			if err := rollupHour(ctx, tx, scope, hour); err != nil {
				return err
			}
		}
		if _, err := putMetric(ctx, tx, scope, hour, metricRow{ts: past(31), n: 1}); err != nil {
			return err
		}
		return saveState(ctx, tx, metricsState{minuteDone: c.Now().Truncate(time.Minute).Unix()})
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.prune(ctx, c.Now(), c.Now().Truncate(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rows := containerRows(t, d.Reader(), "container_metrics_1m"); len(rows) != 3 || rows[0].ts != h {
		t.Errorf("minutes = %+v", rows)
	}
	want := []containerSums{one(past(8), "web"), one(h, "db"), {ts: h, container: "web", cpuSum: 40, cpuMax: 30, cpuN: 2, memSum: 700, memMax: 300, memN: 4}}
	if rows := containerRows(t, d.Reader(), "container_metrics_1h"); !reflect.DeepEqual(rows, want) {
		t.Errorf("hours = %+v, want %+v", rows, want)
	}
	if rows, err := readMetrics(ctx, d.Reader(), scope, hour, 0, h); err != nil || len(rows) != 1 {
		t.Errorf("the hours of the server follow their own limit: %+v, %v", rows, err)
	}
}

func TestS25_CH_4_ContainerSeries(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	m := c.Now().Add(-10 * time.Minute).Truncate(time.Minute).Unix()
	query := SeriesQuery{From: m * 1000, To: (m + 180) * 1000, Res: "1m"}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		return errors.Join(
			mergeContainerMinute(tx.Context(), tx, scope, containerSums{ts: m, container: "web", cpuSum: 40, cpuMax: 30, cpuN: 2, memSum: 601, memMax: 400, memN: 2}),
			mergeContainerMinute(tx.Context(), tx, scope, containerSums{ts: m, container: "db", cpuSum: 9, cpuMax: 9, cpuN: 1}),
			mergeContainerMinute(tx.Context(), tx, scope, containerSums{ts: m + 120, container: "web", cpuMax: 0, cpuN: 1}),
			saveState(tx.Context(), tx, metricsState{minuteDone: m + 180}),
		)
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ContainerSeries(ctx, scope.workspace, scope.id, "web", query)
	want := ContainerSeriesResult{
		Res: "1m", Step: 60, TSMS: []int64{m * 1000, (m + 60) * 1000, (m + 120) * 1000},
		CPU: []*float64{ptr(20.0), nil, ptr(0.0)}, CPUMax: []*float64{ptr(30.0), nil, ptr(0.0)},
		Mem: []*float64{ptr(300.5), nil, nil}, MemMax: []*float64{ptr(400.0), nil, nil},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("series = %+v, %v", got, err)
	}
	// One value per message: when some minutes have none the buckets grow, or single points would stand between gaps.
	for _, tc := range []struct{ sample, send, step int64 }{{10, 130, 180}, {45, 60, 120}, {30, 60, 60}} {
		if err := d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.ExecContext(tx.Context(), "UPDATE servers SET sample_interval_s=?,send_interval_s=? WHERE id=?", tc.sample, tc.send, scope.id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if got, err := s.ContainerSeries(ctx, scope.workspace, scope.id, "web", query); err != nil || got.Step != tc.step {
			t.Errorf("a sample every %d s, sent every %d s = %+v, %v", tc.sample, tc.send, got, err)
		}
	}
	if got, err = s.ContainerSeries(ctx, scope.workspace, scope.id, "gone", query); err != nil || len(got.CPU) == 0 || got.CPU[0] != nil {
		t.Fatalf("a container without history = %+v, %v", got, err)
	}
	for name, query := range map[string]SeriesQuery{"": query, strings.Repeat("a", 129): query, "web": {From: 1, To: 2000, Res: "raw"}} {
		if _, err := s.ContainerSeries(ctx, scope.workspace, scope.id, name, query); !errors.Is(err, ErrQuery) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	if _, err := s.ContainerSeries(ctx, "two", scope.id, "web", query); !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
}
