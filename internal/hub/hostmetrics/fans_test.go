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

func TestS25_FAN_2_FanValidation(t *testing.T) {
	for _, tt := range []struct {
		fans string
		want []observedFan
	}{
		{`null`, nil},
		{`{}`, nil},
		{`[]`, []observedFan{}},
		{`[{"name":"pwmfan","rpm":0}]`, []observedFan{{"pwmfan", ptr(int64(0))}}},
		{`[{"name":"pwmfan","rpm":null}]`, []observedFan{{"pwmfan", nil}}},
		{`[{"name":"pwmfan","rpm":100001}]`, []observedFan{{"pwmfan", nil}}},
		{`[{"name":"pwmfan","rpm":-1}]`, []observedFan{{"pwmfan", nil}}},
		{`[{"name":"a","rpm":1.5},{"name":"","rpm":1},{"name":"b\n","rpm":1},{"name":"c","rpm":1},{"name":"c","rpm":2}]`, []observedFan{{"c", ptr(int64(1))}}},
	} {
		got := decodeSample(t, `{"ts":100,"cpu":7,"fans":`+tt.fans+`}`)
		if *got.cpu != 7 || !reflect.DeepEqual(got.fans, tt.want) {
			t.Errorf("fans %s = %+v", tt.fans, got.fans)
		}
	}
	if got := decodeSample(t, `{"ts":100,"temps":[]}`); got.fans != nil {
		t.Errorf("a sample of an older agent has fans %v", got.fans)
	}
}

func fanRows(t *testing.T, q db.Querier, table string) []fanRow {
	t.Helper()
	rows, err := readRows(t.Context(), q, "SELECT "+fanFields+" FROM "+table+" ORDER BY server_id,ts,fan", func(rows *sql.Rows) (fanRow, error) {
		var row fanRow
		err := rows.Scan(&row.ts, &row.fan, &row.sum, &row.max, &row.n)
		return row, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestS25_FAN_2_S25_FAN_3_FanMinutes(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	send := func(replay bool, fans string) {
		t.Helper()
		c.Advance(10 * time.Second)
		obs := decodeSample(t, fmt.Sprintf(`{"ts":%d%s}`, c.Now().Unix(), fans))
		writeEvaluationFixture(t, d, s, &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), replay: replay, samples: []sample{obs}})
	}
	m := minuteStart(c.Now().Unix())
	send(false, `,"fans":[{"name":"cpu","rpm":1200},{"name":"case","rpm":0}]`)
	send(true, `,"fans":[{"name":"cpu","rpm":1500},{"name":"case","rpm":0}]`)
	send(false, `,"fans":[{"name":"cpu","rpm":null}]`)
	want := []fanRow{{m, "case", 0, 0, 2}, {m, "cpu", 2700, 1500, 2}}
	if rows := fanRows(t, d.Reader(), "fan_metrics_1m"); !reflect.DeepEqual(rows, want) {
		t.Fatalf("minute = %+v", rows)
	}
	latest, err := s.Latest(t.Context(), "one", "server")
	if err != nil || !reflect.DeepEqual(latest.Fans, []observedFan{{"cpu", nil}}) {
		t.Fatalf("latest = %+v, %v", latest.Fans, err)
	}
	send(false, ``)
	if latest, err = s.Latest(t.Context(), "one", "server"); err != nil || len(latest.Fans) != 1 {
		t.Fatalf("a sample without fans dropped them: %+v, %v", latest.Fans, err)
	}
	for range 61 {
		send(false, ``)
	}
	if latest, err = s.Latest(t.Context(), "one", "server"); err != nil || latest.Fans == nil || len(latest.Fans) != 0 {
		t.Fatalf("fans no longer sent = %+v, %v", latest.Fans, err)
	}

	var many []string
	for i := range maxTracked + 1 {
		many = append(many, fmt.Sprintf(`{"name":"f%02d","rpm":1}`, i))
	}
	send(false, `,"fans":[`+strings.Join(many[:maxTracked-1], ",")+`]`)
	send(false, `,"fans":[`+strings.Join(many[maxTracked-1:], ",")+`,{"name":"cpu","rpm":9}]`)
	names, err := readTrackedNames(t.Context(), d.Reader(), trackedFan, "server")
	if err != nil || len(names) != maxTracked {
		t.Fatalf("%d fans are kept, %v", len(names), err)
	}
}

func TestS25_FAN_3_S25_FAN_4_FanHoursAndSeries(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	h := c.Now().Add(-2 * time.Hour).Truncate(time.Hour).Unix()
	old, stale := now8Days(c.Now())
	if err := d.Write(ctx, func(tx *db.Tx) error {
		ctx := tx.Context()
		for _, row := range []fanRow{
			{h, "cpu", 3001, 1600, 2},
			{h + 120, "cpu", 0, 0, 1},
			{h, "case", 0, 0, 1},
			{old, "cpu", 5, 5, 1},
			{stale, "cpu", 5, 5, 1},
		} {
			if err := mergeFanMinute(ctx, tx, scope, row); err != nil {
				return err
			}
		}
		if err := errors.Join(rollupHour(ctx, tx, scope, h), rollupHour(ctx, tx, scope, h), rollupHour(ctx, tx, scope, old), rollupHour(ctx, tx, scope, stale)); err != nil {
			return err
		}
		return saveState(ctx, tx, metricsState{minuteDone: c.Now().Truncate(time.Minute).Unix()})
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.prune(ctx, c.Now(), c.Now().Truncate(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rows := fanRows(t, d.Reader(), "fan_metrics_1m"); len(rows) != 3 {
		t.Errorf("minutes = %+v", rows)
	}
	want := []fanRow{{old, "cpu", 5, 5, 1}, {h, "case", 0, 0, 1}, {h, "cpu", 3001, 1600, 3}}
	if rows := fanRows(t, d.Reader(), "fan_metrics_1h"); !reflect.DeepEqual(rows, want) {
		t.Errorf("hours = %+v", rows)
	}

	query := SeriesQuery{From: h * 1000, To: (h + 180) * 1000, Res: "1m"}
	got, err := s.FanSeries(ctx, scope.workspace, scope.id, query)
	fans := map[string]FanSeries{
		"cpu":  {Avg: []*float64{ptr(1500.5), nil, ptr(0.0)}, Max: []*float64{ptr(1600.0), nil, ptr(0.0)}},
		"case": {Avg: []*float64{ptr(0.0), nil, nil}, Max: []*float64{ptr(0.0), nil, nil}},
	}
	if err != nil || got.Step != 60 || len(got.TSMS) != 3 || !reflect.DeepEqual(got.Fans, fans) {
		t.Fatalf("series = %+v, %v", got, err)
	}
	if none, err := s.FanSeries(ctx, scope.workspace, scope.id, SeriesQuery{From: (h - 600) * 1000, To: h * 1000, Res: "1m"}); err != nil || none.Fans == nil || len(none.Fans) != 0 {
		t.Fatalf("a server without fans = %+v, %v", none, err)
	}
	if _, err := s.FanSeries(ctx, "two", scope.id, query); !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
}
