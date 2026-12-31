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

func decodeSample(t *testing.T, raw string) sample {
	t.Helper()
	message, err := decodeMetrics(sampleJSON(raw))
	if err != nil {
		t.Fatal(err)
	}
	return message.samples[0]
}

func TestS3_ING_12_S3_MSG_5_TemperatureValidation(t *testing.T) {
	many := func(n int) string {
		sensors := make([]string, n)
		for i := range sensors {
			sensors[i] = fmt.Sprintf(`{"name":"s%d","kind":"other","c":20}`, i)
		}
		return "[" + strings.Join(sensors, ",") + "]"
	}
	for _, tt := range []struct {
		temps string
		want  []observedTemp
	}{
		{`null`, nil},
		{`{}`, nil},
		{`[{"name":"","kind":"cpu","c":1}]`, []observedTemp{}},
		{`[{"name":"a\nb","kind":"cpu","c":1}]`, []observedTemp{}},
		{`[{"name":"` + strings.Repeat("é", 33) + `","kind":"cpu","c":1}]`, []observedTemp{}},
		{`[{"name":"CPU","kind":"cpu","c":"1"}]`, []observedTemp{}},
		{`[{"name":"CPU","kind":"skin","c":1}]`, []observedTemp{{"CPU", tempOther, ptr(1.0)}}},
		{`[{"name":"CPU","kind":"cpu","c":201}]`, []observedTemp{{"CPU", tempCPU, nil}}},
		{`[{"name":"CPU","kind":"cpu","c":-101}]`, []observedTemp{{"CPU", tempCPU, nil}}},
		{`[{"name":"a","kind":"cpu","c":1},{"name":"a","kind":"disk","c":1}]`, []observedTemp{{"a", tempCPU, ptr(1.0)}}},
	} {
		got := decodeSample(t, `{"ts":100,"cpu":7,"temps":`+tt.temps+`}`)
		if *got.cpu != 7 || !reflect.DeepEqual(got.temps, tt.want) {
			t.Errorf("temps %.60s = %+v", tt.temps, got.temps)
		}
	}
	if got := decodeSample(t, `{"ts":100,"temps":`+many(65)+`}`); len(got.temps) != maxTracked {
		t.Errorf("65 sensors: kept %d", len(got.temps))
	}
	for _, temps := range []string{`[]`, `[{"name":"CPU","kind":"cpu","c":null}]`, `[{"name":"CPU","kind":"cpu","c":-40.5,"rpm":1}]`, many(64)} {
		if got := decodeSample(t, `{"ts":100,"temps":`+temps+`}`); got.temps == nil {
			t.Errorf("temps %.60s not kept", temps)
		}
	}
	if got := decodeSample(t, `{"ts":100}`); got.temps != nil {
		t.Errorf("a sample of an older agent has temps %v", got.temps)
	}
}

func TestS3_ING_12_SensorCap(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	send := func(names ...string) {
		t.Helper()
		c.Advance(10 * time.Second)
		obs := sample{metricRow: metricRow{ts: c.Now().Unix()}, temps: []observedTemp{}}
		for _, name := range names {
			obs.temps = append(obs.temps, observedTemp{Name: name, Kind: tempOther, C: ptr(30.0)})
		}
		writeEvaluationFixture(t, d, s, &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{obs}})
	}
	var full []string
	for i := range maxTracked {
		full = append(full, fmt.Sprintf("s%02d", i))
	}
	send(full...)
	send("extra", "s00")
	names, err := readTrackedNames(t.Context(), d.Reader(), trackedSensor, "server")
	if err != nil || len(names) != maxTracked || strings.Contains(strings.Join(names, " "), "extra") {
		t.Fatal(names, err)
	}
}

func TestS3_ROL_7_S3_DB_7_TemperatureTiers(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	a, b := serverScope{"one", "server"}, serverScope{"one", "b"}
	h := c.Now().Add(-3 * time.Hour).Truncate(time.Hour).Unix()
	reading := func(ts, milli int64) tempRow {
		return tempRow{ts: ts, sensor: "CPU", kind: tempCPU, sum: milli, max: milli, n: 1}
	}
	readings := []tempRow{reading(h, 50100), reading(h, 61003), reading(h, -5000), reading(h+60, 70001)}
	old, stale := now8Days(c.Now())
	if err := d.Write(ctx, func(tx *db.Tx) error {
		ctx := tx.Context()
		if err := addStoreServer(ctx, tx, b); err != nil {
			return err
		}
		for i := range readings {
			if err := errors.Join(mergeTempMinute(ctx, tx, a, readings[i]), mergeTempMinute(ctx, tx, b, readings[len(readings)-1-i])); err != nil {
				return err
			}
		}
		for range 2 {
			if err := errors.Join(rollupHour(ctx, tx, a, h), rollupHour(ctx, tx, b, h)); err != nil {
				return err
			}
		}
		if err := errors.Join(mergeTempMinute(ctx, tx, a, reading(old, 1)), rollupHour(ctx, tx, a, old), mergeTempMinute(ctx, tx, a, reading(stale, 1)), rollupHour(ctx, tx, a, stale)); err != nil {
			return err
		}
		return saveState(ctx, tx, metricsState{minuteDone: c.Now().Truncate(time.Minute).Unix()})
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.prune(ctx, c.Now(), c.Now().Truncate(time.Hour)); err != nil {
		t.Fatal(err)
	}
	minutes := []tempRow{{h, "CPU", tempCPU, 106103, 61003, 3}, {h + 60, "CPU", tempCPU, 70001, 70001, 1}}
	hours := []tempRow{{h, "CPU", tempCPU, 176104, 70001, 4}}
	for _, scope := range []serverScope{a, b} {
		got, err := readTemps(ctx, d.Reader(), scope, minute, 0, c.Now().Unix())
		if err != nil || !reflect.DeepEqual(got, minutes) {
			t.Errorf("%s minutes = %+v, %v", scope.id, got, err)
		}
		want := hours
		if scope == a {
			want = append([]tempRow{{old, "CPU", tempCPU, 1, 1, 1}}, hours...)
		}
		got, err = readTemps(ctx, d.Reader(), scope, hour, 0, c.Now().Unix())
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s hours = %+v, %v", scope.id, got, err)
		}
	}
}

// now8Days returns an hour past the minute retention but inside the hourly one, and one past both.
func now8Days(now time.Time) (int64, int64) {
	return now.AddDate(0, 0, -8).Truncate(time.Hour).Unix(), now.AddDate(0, 0, -366).Truncate(time.Hour).Unix()
}

func TestS3_THR_8_S3_ALR_4_S3_LAT_3_TemperatureAlerts(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	send := func(raw string) {
		t.Helper()
		c.Advance(10 * time.Second)
		obs := decodeSample(t, fmt.Sprintf(`{"ts":%d%s}`, c.Now().Unix(), raw))
		writeEvaluationFixture(t, d, s, &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{obs}})
	}
	want := func(states ...string) {
		t.Helper()
		got, err := readRows(ctx, d.Reader(), "SELECT kind||' '||detail_id||' '||state||': '||last_reason FROM incidents ORDER BY kind",
			func(rows *sql.Rows) (string, error) {
				var line string
				err := rows.Scan(&line)
				return line, err
			})
		if err != nil || strings.Join(got, "\n") != strings.Join(states, "\n") {
			t.Fatalf("incidents %q, %v, want %q", got, err, states)
		}
	}
	const board = `{"name":"acpitz","kind":"other","c":120}`
	for i := range 31 {
		if i == 30 {
			want()
		}
		if i%6 == 0 {
			send(`,"disks":[],"temps":[{"name":"CPU","kind":"cpu","c":84.2},{"name":"nvme0","kind":"disk","c":70.9},` + board + `]`)
		} else {
			send(`,"temps":[{"name":"CPU","kind":"cpu","c":84.2},` + board + `]`)
		}
	}
	const cpuOpen = "cpu_temp CPU open: CPU at 84.2 °C for 5 min (threshold 80 °C)"
	want(cpuOpen, "disk_temp nvme0 open: nvme0 at 70.9 °C for 5 min (threshold 70 °C)")

	send(`,"temps":[{"name":"CPU","kind":"cpu","c":null}]`)
	latest, err := s.Latest(ctx, "one", "server")
	if err != nil || len(latest.Temps) != 2 || latest.Temps[0].C != nil || latest.Temps[1].Name != "nvme0" {
		t.Fatalf("latest temps = %+v, %v", latest.Temps, err)
	}
	live, err := s.Live(ctx, "one")
	if item := live.Servers["server"]; err != nil || item.CPUTemp != nil || item.DiskTemp == nil || *item.DiskTemp != 70.9 {
		t.Fatalf("live = %+v, %v", live.Servers["server"], err)
	}
	send(``)
	want(cpuOpen, "disk_temp nvme0 open: nvme0 at 70.9 °C for 5 min (threshold 70 °C)")
	send(`,"disks":[],"temps":[{"name":"CPU","kind":"cpu","c":76}]`)
	want(cpuOpen, "disk_temp nvme0 resolved: sensor gone")
	send(`,"temps":[{"name":"CPU","kind":"cpu","c":75}]`)
	want(cpuOpen, "disk_temp nvme0 resolved: sensor gone")
	send(`,"temps":[{"name":"CPU","kind":"cpu","c":74}]`)
	want("cpu_temp CPU resolved: back to normal", "disk_temp nvme0 resolved: sensor gone")

	// The mount list failed on this disk tick, the disk sensors did not.
	send(`,"temps":[{"name":"CPU","kind":"cpu","c":50},{"name":"sda","kind":"disk","c":41}]`)
	if latest, err = s.Latest(ctx, "one", "server"); err != nil || len(latest.Temps) != 2 || latest.Temps[1].Name != "sda" {
		t.Fatalf("latest temps without mounts = %+v, %v", latest.Temps, err)
	}
}

func TestS3_API_11_TemperatureSeries(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	m := c.Now().Add(-10 * time.Minute).Truncate(time.Minute).Unix()
	query := SeriesQuery{From: m * 1000, To: (m + 180) * 1000, Res: "1m"}
	empty, err := s.TempSeries(ctx, scope.workspace, scope.id, query)
	if err != nil || len(empty.Sensors) != 0 || empty.Sensors == nil {
		t.Fatal(empty, err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for i := range 65 {
			row := tempRow{ts: m + 60, sensor: fmt.Sprintf("s%02d", i), kind: tempDisk, sum: 81000, max: 41000, n: 2}
			if i == 0 {
				row.ts = m
			}
			if err := mergeTempMinute(tx.Context(), tx, scope, row); err != nil {
				return err
			}
		}
		return saveState(tx.Context(), tx, metricsState{minuteDone: m + 120})
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.TempSeries(ctx, scope.workspace, scope.id, query)
	one := got.Sensors["s01"]
	if err != nil || len(got.Sensors) != 64 || len(got.TSMS) != 3 || one.Kind != tempDisk || one.Avg[0] != nil ||
		*one.Avg[1] != 40.5 || *one.Max[1] != 41 || got.Sensors["s00"].Avg != nil {
		t.Fatal(got, err)
	}
	if _, err := s.TempSeries(ctx, scope.workspace, scope.id, SeriesQuery{From: 1, To: 2000, Res: "raw"}); !errors.Is(err, ErrQuery) {
		t.Fatal(err)
	}
	if _, err := s.TempSeries(ctx, "two", scope.id, query); !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
}
