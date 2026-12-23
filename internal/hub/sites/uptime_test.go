package sites

import (
	"reflect"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS2_UP_1_S2_UP_2_IntervalCoverage(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	stamp := start.UnixMilli()
	status := []StatusRow{{stamp - 5000, up}, {stamp + 55000, down}, {stamp + 70000, paused}}
	checks := []Check{
		{TSMS: stamp - 10000, IntervalS: 30, OK: true},
		{TSMS: stamp + 60000, IntervalS: 30, Trigger: 1},
		{TSMS: stamp + 90000, IntervalS: 30, Trigger: 3},
	}
	got := summarizeHour(start, start.Add(100*time.Second), stamp+10000, status, checks, nil)
	want := Hour{TS: start.Unix(), DownS: 10, PausedS: 30, UnknownS: 20}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hour = %+v, want %+v", got, want)
	}
	uncounted := summarizeHour(start, start.Add(time.Hour), stamp, status[:1], checks[2:], nil)
	if uncounted.UnknownS != 3600 || uncounted.Checks != 0 {
		t.Fatalf("uncounted = %+v", uncounted)
	}
}

func TestS2_UP_3_LatencyAndDailyCoverage(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	stamp := start.UnixMilli()
	checks := []Check{
		{TSMS: stamp, IntervalS: 30, OK: true, LatencyMS: 4},
		{TSMS: stamp + 1000, IntervalS: 30, LatencyMS: 9},
		{TSMS: stamp + 2000, IntervalS: 30, LatencyMS: 99, Trigger: 2},
	}
	h := summarizeHour(start, start.Add(time.Hour), stamp, []StatusRow{{stamp, down}}, checks, nil)
	if h.Checks != 2 || h.Fails != 1 || h.AvgMS != 6 || h.P95MS != 9 || h.MaxMS != 9 {
		t.Fatalf("hour statistics = %+v", h)
	}
	out := summarizeUptime([]Hour{h}, start.Add(time.Hour), 1)
	day := out.Days[0]
	if day.Pct == nil || *day.Pct != 0 || !day.Partial || day.AvgMS == nil || *day.AvgMS != 6 {
		t.Fatalf("day = %+v", day)
	}
}

func TestS2_UP_4_StoredAndLiveHours(t *testing.T) {
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	now := writer.clock.Now().Truncate(time.Hour).Add(time.Hour + time.Minute)
	last := now.Truncate(time.Hour).Add(-time.Hour)
	var site Site
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO maintenance_state (task, watermark_ms) VALUES ('sites',?)", last.UnixMilli()); err != nil {
			return err
		}
		if err := putHour(ctx, tx, "one", "site", Hour{TS: last.Unix(), Checks: 1, AvgMS: 81}); err != nil {
			return err
		}
		var err error
		site, err = readSite(ctx, tx, "one", "site")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	hours, err := hoursFor(ctx, d.Reader(), "one", []Site{site}, last.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	got := hours[site.ID]
	if len(got) != 3 || got[0].UnknownS != 3600 || got[1].AvgMS != 81 || got[2].UnknownS != 60 {
		t.Fatalf("hours = %+v", got)
	}
}

func TestS2_UP_4_OldMissingHoursRemainUnknown(t *testing.T) {
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	start := writer.clock.Now()
	now := start.Add(4*time.Hour + time.Minute)
	stamp := now.Truncate(time.Hour).UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO maintenance_state (task,watermark_ms) VALUES ('sites',?)", start.Add(-time.Hour).UnixMilli()); err != nil {
			return err
		}
		if _, err := appendStatus(ctx, tx, "one", "site", up); err != nil {
			return err
		}
		return insertCheck(ctx, tx, "one", "site", Check{TSMS: stamp - 4*hourS*1000, IntervalS: 86400, OK: true})
	}); err != nil {
		t.Fatal(err)
	}
	site, err := readSite(ctx, d.Reader(), "one", "site")
	if err != nil {
		t.Fatal(err)
	}
	result, err := hoursFor(ctx, d.Reader(), "one", []Site{site}, start, now)
	if err != nil {
		t.Fatal(err)
	}
	hours := result[site.ID]
	if len(hours) != 5 || hours[0].UnknownS != 3600 || hours[1].UnknownS != 3600 ||
		hours[2].UnknownS != 0 || hours[3].UnknownS != 0 || hours[4].UnknownS != 0 {
		t.Fatalf("out-of-cap hours and live hours = %+v", hours)
	}
}
