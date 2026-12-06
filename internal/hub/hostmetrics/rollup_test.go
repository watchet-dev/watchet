package hostmetrics

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func minuteFixture(t *testing.T, d *db.DB, scope serverScope, rows ...metricRow) {
	t.Helper()
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		for _, row := range rows {
			if _, err := putMetric(tx.Context(), tx, scope, raw, row); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS3_ROL_3_OneDenseMinute(t *testing.T) {
	for _, test := range []struct {
		counts []int
		want   int
	}{
		{[]int{20040, 1, 1}, 1},
		{[]int{12000, 8000, 1}, 2},
		{[]int{0, 12000, 9000}, 2},
		{[]int{1, 2, 3}, 3},
	} {
		if got := rangeLength(test.counts); got != test.want {
			t.Errorf("counts %v: got %d want %d", test.counts, got, test.want)
		}
	}
}

func TestS3_ROL_3_CountStopsAfterRowLimit(t *testing.T) {
	t.Parallel()
	d := storeDB(t)
	scopes := make([]serverScope, 400)
	err := d.Write(t.Context(), func(tx *db.Tx) error {
		for i := range scopes {
			scopes[i] = serverScope{"one", fmt.Sprintf("s%03d", i)}
			if err := addStoreServer(tx.Context(), tx, scopes[i]); err != nil {
				return err
			}
		}
		// Every server fills minute 6000 (24 000 rows); one row sits 59 minutes later.
		if _, err := tx.ExecContext(tx.Context(), `WITH RECURSIVE s(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM s WHERE n<59)
			INSERT INTO metrics_raw (server_id, ts) SELECT servers.id, 6000+s.n FROM servers, s`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(tx.Context(), `INSERT INTO metrics_raw (server_id, ts) VALUES ('s000', 6000+59*60)`); err != nil {
			return err
		}
		for _, test := range []struct {
			from    int64
			counted int
		}{{6000, 1}, {6060, 60}} {
			counts := make([]int, 60)
			counted, err := countRawMinutes(tx.Context(), tx, scopes, test.from, counts)
			if err != nil {
				return err
			}
			if counted != test.counted || rangeLength(counts[:counted]) != test.counted {
				t.Errorf("from %d: counted %d minutes, counts %v", test.from, counted, counts)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestS3_ROL_1_S3_ROL_2_S3_ROL_3_S3_ROL_5_S3_ROL_6_S3_MNT_1_TiersAndLateRows(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	hourTS := c.Now().Add(-3 * time.Hour).Truncate(time.Hour).Unix()
	minuteFixture(t, d, scope,
		metricRow{ts: hourTS + 1, cpu: ptr(10.0), memUsed: ptr(int64(11)), memTotal: ptr(int64(90)), uptime: ptr(int64(12))},
		metricRow{ts: hourTS + 2, memUsed: ptr(int64(20)), memTotal: ptr(int64(88)), uptime: ptr(int64(30))},
		metricRow{ts: hourTS + 61, cpu: ptr(30.0), memUsed: ptr(int64(50)), memTotal: ptr(int64(99)), uptime: ptr(int64(25))},
	)
	if err := s.initializeMinutes(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := readState(ctx, d.Reader())
	if err != nil || state.minuteDone != hourTS-60 {
		t.Fatal(state, err)
	}
	roll := func(ctx context.Context) error {
		return d.WriteLow(ctx, func(tx *db.Tx) error { return s.rollup(ctx, tx, time.Unix(hourTS, 0)) })
	}
	if err := roll(ctx); !errors.Is(err, errMinutesPending) {
		t.Fatal(err)
	}
	if err := s.processMinutes(ctx); err != nil {
		t.Fatal(err)
	}
	if err := roll(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := readMetrics(ctx, d.Reader(), scope, hour, hourTS, hourTS+3600)
	if err != nil || len(before) != 1 || before[0].n != 3 || *before[0].memUsed != 27 || *before[0].cpuMax != 30 ||
		*before[0].uptime != 30 || *before[0].memTotal != 99 || before[0].swapUsed != nil {
		t.Fatal(before, err)
	}
	if err := roll(ctx); err != nil {
		t.Fatal(err)
	}
	again, err := readMetrics(ctx, d.Reader(), scope, hour, hourTS, hourTS+3600)
	if err != nil || !reflect.DeepEqual(before, again) {
		t.Fatal(again, err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := putMetric(tx.Context(), tx, scope, raw, metricRow{ts: hourTS + 3, cpu: ptr(99.0)}); err != nil {
			return err
		}
		if err := markDirty(tx.Context(), tx, scope, hourTS); err != nil {
			return err
		}
		_, err := tx.ExecContext(tx.Context(), `INSERT INTO maintenance_state(task,watermark_ms) VALUES ('metrics',?)`, hourTS*1000)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := roll(ctx); !errors.Is(err, errMinutesPending) {
		t.Fatal(err)
	}
	if err := s.processMinutes(ctx); err != nil {
		t.Fatal(err)
	}
	late, err := readMetrics(ctx, d.Reader(), scope, hour, hourTS, hourTS+3600)
	if err != nil || len(late) != 1 || late[0].n != 4 || *late[0].cpuMax != 99 {
		t.Fatal(late, err)
	}
	state, err = readState(ctx, d.Reader())
	if err != nil || state.minuteDone != eligibleMinute(c.Now()) {
		t.Fatal(state, err)
	}
}

func TestS3_ROL_3_StartEmptyOrFutureRows(t *testing.T) {
	for _, future := range []bool{false, true} {
		d, s, _, c := fixtureIngest(t, false)
		scope := serverScope{"one", "server"}
		if future {
			minuteFixture(t, d, scope, metricRow{ts: c.Now().Add(5 * time.Minute).Unix()})
		}
		if err := s.initializeMinutes(t.Context()); err != nil {
			t.Fatal(err)
		}
		state, err := readState(t.Context(), d.Reader())
		if err != nil || state.minuteDone != eligibleMinute(c.Now()) {
			t.Fatal(state, err)
		}
	}
}
