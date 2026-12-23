package sites

import (
	"context"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

func TestS20_UP_1_DowntimeInsideAWindowIsCountedApart(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	ms := func(minute int) int64 { return start.Add(time.Duration(minute) * time.Minute).UnixMilli() }
	// Down from 10:10 to 10:40; one window covers 10:20 to 10:30, another overlaps it up to 10:35.
	statuses := []StatusRow{{ms(-5), up}, {ms(10), down}, {ms(40), up}}
	checks := []Check{{TSMS: ms(-1), IntervalS: 3600, OK: true}}
	covered := []windows.Span{{From: ms(20), To: ms(30)}, {From: ms(25), To: ms(35)}}
	h := summarizeHour(start, start.Add(time.Hour), 0, statuses, checks, covered)
	if h.DownS != 15*60 || h.MaintS != 15*60 || h.UnknownS != 0 || h.PausedS != 0 {
		t.Fatalf("hour = %+v", h)
	}
	var total uptimeTotals
	total.add(h, start.Add(2*time.Hour))
	// 45 minutes count, 15 of them down.
	if got := total.pct(); got == nil || *got != 0.6667 {
		t.Fatalf("uptime = %v", got)
	}
}

func TestS20_UP_2_DayNamesItsMaintenance(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	var hours []Hour
	for i := range 24 {
		h := Hour{TS: now.Add(time.Duration(i-24) * time.Hour).Unix()}
		if i < 2 {
			h.MaintS = hourS
		}
		hours = append(hours, h)
	}
	day := uptimeDays(hours, now, 2)[0]
	if day.Day != "2026-01-01" || day.MaintS != 2*hourS || day.Pct == nil || *day.Pct != 1 || day.Partial {
		t.Fatalf("day = %+v", day)
	}
}

func TestS20_ALR_4_SiteIsCheckedAgainAfterTheWindow(t *testing.T) {
	t.Parallel()
	d, writer := fixtureWriter(t)
	ran := make(chan schedule.Key, 1)
	s := &Service{
		db: d, clock: writer.clock,
		scopes: map[schedule.Key]checkScope{"site:site": {workspace: "one", interval: time.Hour}},
		scheduler: schedule.New(writer.clock, 1, func(_ context.Context, key schedule.Key, _ schedule.Trigger) (any, error) {
			ran <- key
			return nil, nil
		}, func(int64) int64 { return 0 }),
	}
	s.scheduler.Start(t.Context())
	t.Cleanup(func() {
		if err := s.scheduler.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	end := writer.clock.Now()
	recheck := func(source string, checks ...Check) bool {
		t.Helper()
		var done bool
		if err := d.Write(t.Context(), func(tx *db.Tx) error {
			for _, check := range checks {
				if err := insertCheck(t.Context(), tx, "one", "site", check); err != nil {
					return err
				}
			}
			var err error
			done, err = resolver{service: s, source: source}.Recheck(t.Context(), tx, "one", "site", end)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return done
	}
	at := end.UnixMilli()
	// A check from before the end and a draft's one after it say nothing about the site after the window.
	if recheck("site", Check{TSMS: at - 1000, IntervalS: 3600}, Check{TSMS: at + 1000, IntervalS: 3600, Trigger: 3}) {
		t.Fatal("the alert went out without a check after the window")
	}
	select {
	case key := <-ran:
		if key != "site:site" {
			t.Fatalf("checked %s", key)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no check was started")
	}
	if !recheck("site", Check{TSMS: at + 2000, IntervalS: 3600}) {
		t.Fatal("a check after the window was not accepted")
	}
	// A certificate that is no longer checked has nothing to wait for.
	if !recheck("ssl") {
		t.Fatal("waits for a check that will never come")
	}
}
