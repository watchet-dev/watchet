package heartbeats

import (
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/windows"
)

var base = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func ms(d time.Duration) int64 { return base.Add(d).UnixMilli() }

func periodic(period, grace time.Duration) Heartbeat {
	h := Heartbeat{ID: "h", Schedule: Schedule{Kind: periodSchedule, PeriodS: int(period.Seconds()), GraceS: int(grace.Seconds())}}
	h.Status, h.StatusSinceMS, h.AnchorMS = statusNew, ms(0), ms(0)
	return h
}

func value(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestS10_ST_1_PingsMoveTheStatus(t *testing.T) {
	h := periodic(time.Hour, 10*time.Minute)
	if h.DeadlineMS = deadline(h); h.DeadlineMS != nil {
		t.Fatal("a new heartbeat has a deadline")
	}
	if _, c := applyPing(&h, kindStart, "", ms(time.Minute)); h.Status != statusNew || c.logged || c.open {
		t.Fatalf("a start left new: %s %+v", h.Status, c)
	}
	if _, c := applyPing(&h, kindSuccess, "", ms(2*time.Minute)); h.Status != statusUp || !c.logged || c.open || c.resolve {
		t.Fatalf("first success: %s %+v", h.Status, c)
	}
	if _, c := applyPing(&h, kindFail, "disk full", ms(3*time.Minute)); h.Status != statusDown || !c.open || c.reason != "failure reported: disk full" {
		t.Fatalf("failure: %s %+v", h.Status, c)
	}
	if _, c := applyPing(&h, kindFail, "", ms(4*time.Minute)); !c.open || c.logged || c.reason != "failure reported" {
		t.Fatalf("second failure must update the open incident only: %+v", c)
	}
	if _, c := applyPing(&h, kindSuccess, "", ms(5*time.Minute)); h.Status != statusUp || !c.resolve || c.reason != "ping received" {
		t.Fatalf("recovery: %s %+v", h.Status, c)
	}
	fresh := periodic(time.Hour, time.Minute)
	if _, c := applyPing(&fresh, kindFail, "", ms(time.Minute)); fresh.Status != statusDown || !c.open {
		t.Fatal("a failure as the first ping must go down at once")
	}
}

func TestS10_ST_2_ScheduleDeadlines(t *testing.T) {
	h := periodic(time.Hour, 10*time.Minute)
	applyPing(&h, kindSuccess, "", ms(0))
	if got, want := value(h.DeadlineMS), ms(70*time.Minute); got != want {
		t.Fatalf("period deadline = %d, want %d", got, want)
	}
	if _, due := expire(&h, ms(70*time.Minute-time.Millisecond)); due {
		t.Fatal("expired before the deadline")
	}
	c, due := expire(&h, ms(70*time.Minute))
	if !due || h.Status != statusDown || h.DeadlineMS != nil || c.reason != "missed: no ping by 2026-01-01 01:00 UTC" {
		t.Fatalf("missed: %v %s %+v", due, h.Status, c)
	}

	cron := Heartbeat{Schedule: Schedule{Kind: cronSchedule, Cron: "30 3 * * *", TimeZone: "Europe/Berlin", GraceS: 3600}}
	cron.Status = statusNew
	applyPing(&cron, kindSuccess, "", ms(2*time.Hour+31*time.Minute)) // 03:31 in Berlin, after today's run
	if got, want := value(cron.DeadlineMS), ms(24*time.Hour+2*time.Hour+30*time.Minute+time.Hour); got != want {
		t.Fatalf("cron deadline = %v, want %v", time.UnixMilli(got).UTC(), time.UnixMilli(want).UTC())
	}
	if got, want := value(nextDue(cron)), ms(24*time.Hour+2*time.Hour+30*time.Minute); got != want {
		t.Fatalf("next due = %v", time.UnixMilli(got).UTC())
	}
	rearm(&cron, ms(30*time.Hour), false)
	if got, want := value(cron.DeadlineMS), ms(48*time.Hour+2*time.Hour+30*time.Minute+time.Hour); got != want {
		t.Fatalf("rearmed cron deadline = %v", time.UnixMilli(got).UTC())
	}
}

func cronAt(expr, zone string) Heartbeat {
	h := Heartbeat{Schedule: Schedule{Kind: cronSchedule, Cron: expr, TimeZone: zone, GraceS: 3600}}
	h.Status = statusNew
	return h
}

func at(t *testing.T, stamp string) time.Time {
	t.Helper()
	moment, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

// A cron daemon runs a job with a fixed hour once in the hour an autumn clock change repeats.
func TestS10_ST_8_RepeatedHourExpectsOneRun(t *testing.T) {
	for _, tc := range []struct{ expr, zone, ping, due string }{
		{"30 2 * * *", "Europe/Berlin", "2026-10-25T02:30:20+02:00", "2026-10-26T02:30:00+01:00"},
		{"0 3 * * *", "Europe/Bucharest", "2026-10-25T03:00:20+03:00", "2026-10-26T03:00:00+02:00"},
		{"0,30 2 * * *", "Europe/Berlin", "2026-10-25T02:30:20+02:00", "2026-10-26T02:00:00+01:00"},
		// Lord Howe Island moves its clocks by half an hour.
		{"45 1 * * *", "Australia/Lord_Howe", "2026-04-05T01:45:20+11:00", "2026-04-06T01:45:00+10:30"},
		// The hour after the repeated one is an ordinary run.
		{"0 2,3 * * *", "Europe/Berlin", "2026-10-25T02:00:20+02:00", "2026-10-25T03:00:00+01:00"},
		// Jobs of every hour run by the elapsed time, in both passes.
		{"30 * * * *", "Europe/Berlin", "2026-10-25T02:30:20+02:00", "2026-10-25T02:30:00+01:00"},
	} {
		h := cronAt(tc.expr, tc.zone)
		applyPing(&h, kindSuccess, "", at(t, tc.ping).UnixMilli())
		if got, want := value(nextDue(h)), at(t, tc.due); got != want.UnixMilli() {
			t.Errorf("%s in %s after %s: due %s, want %s", tc.expr, tc.zone, tc.ping, time.UnixMilli(got).UTC(), want.UTC())
		}
	}
}

func TestS10_ST_9_EarlyPingCountsForItsRun(t *testing.T) {
	const daily, zone = "0 3 * * *", "UTC"
	due := func(h Heartbeat) string { return time.UnixMilli(value(nextDue(h))).UTC().Format(time.RFC3339) }
	early := cronAt(daily, zone)
	applyPing(&early, kindSuccess, "", at(t, "2026-06-01T02:59:58Z").UnixMilli())
	if got := due(early); got != "2026-06-02T03:00:00Z" {
		t.Errorf("a ping two seconds early left the same run due: %s", got)
	}
	if _, expired := expire(&early, at(t, "2026-06-01T04:00:00Z").UnixMilli()); expired {
		t.Error("the run that pinged early was reported missed")
	}
	sooner := cronAt(daily, zone)
	applyPing(&sooner, kindSuccess, "", at(t, "2026-06-01T02:58:59Z").UnixMilli())
	if got := due(sooner); got != "2026-06-01T03:00:00Z" {
		t.Errorf("a ping over a minute early counted for the run: %s", got)
	}
	// A run that started long before belongs to an earlier occurrence, even when it ends just before the next one.
	long := cronAt("0 * * * *", zone)
	applyPing(&long, kindStart, "", at(t, "2026-06-01T02:00:01Z").UnixMilli())
	applyPing(&long, kindSuccess, "", at(t, "2026-06-01T02:59:58Z").UnixMilli())
	if got := due(long); got != "2026-06-01T03:00:00Z" {
		t.Errorf("a long run took the next occurrence too: %s", got)
	}
	started := cronAt(daily, zone)
	applyPing(&started, kindStart, "", at(t, "2026-06-01T02:59:58Z").UnixMilli())
	applyPing(&started, kindSuccess, "", at(t, "2026-06-01T02:59:59Z").UnixMilli())
	if got := due(started); got != "2026-06-02T03:00:00Z" {
		t.Errorf("a short run that began early left the same run due: %s", got)
	}
	// With a run every minute a ping belongs to the run just before it.
	minutely := cronAt("* * * * *", zone)
	applyPing(&minutely, kindSuccess, "", at(t, "2026-06-01T03:00:05Z").UnixMilli())
	if got := due(minutely); got != "2026-06-01T03:01:00Z" {
		t.Errorf("a ping skipped the next minute: %s", got)
	}
}

func TestS10_ST_3_RunMustFinishWithinGrace(t *testing.T) {
	h := periodic(24*time.Hour, 5*time.Minute)
	applyPing(&h, kindStart, "", ms(time.Minute))
	if got := value(h.DeadlineMS); got != ms(6*time.Minute) {
		t.Fatalf("run deadline of a new heartbeat = %d", got)
	}
	c, due := expire(&h, ms(6*time.Minute))
	if !due || h.Status != statusDown || c.reason != "run did not finish" || h.RunStartedMS != nil {
		t.Fatalf("unfinished run: %v %s %+v", due, h.Status, c)
	}
	h = periodic(24*time.Hour, 5*time.Minute)
	applyPing(&h, kindSuccess, "", ms(0))
	applyPing(&h, kindStart, "", ms(time.Hour))
	duration, c := applyPing(&h, kindSuccess, "", ms(time.Hour+3*time.Minute))
	if value(duration) != (3*time.Minute).Milliseconds() || value(h.LastDurationMS) != value(duration) || c.open {
		t.Fatalf("finished run: %d %+v", value(duration), c)
	}
	applyPing(&h, kindFail, "", ms(2*time.Hour))
	applyPing(&h, kindStart, "", ms(3*time.Hour))
	if h.DeadlineMS != nil || h.RunStartedMS == nil {
		t.Fatal("a down heartbeat records the run without a deadline")
	}
}

func TestS10_ST_5_PauseAndResume(t *testing.T) {
	h := periodic(time.Hour, time.Minute)
	if !pause(&h, ms(time.Minute)) || h.Status != statusPaused || pause(&h, ms(2*time.Minute)) {
		t.Fatal("pause is not idempotent")
	}
	applyPing(&h, kindFail, "", ms(3*time.Minute))
	if h.Status != statusPaused || h.LastPingKind != kindFail || h.DeadlineMS != nil {
		t.Fatal("a paused heartbeat must record pings without changing state")
	}
	if !resume(&h, ms(4*time.Minute)) || h.Status != statusUp || value(h.DeadlineMS) != ms(65*time.Minute) {
		t.Fatalf("resume after a ping: %s %d", h.Status, value(h.DeadlineMS))
	}
	if resume(&h, ms(5*time.Minute)) {
		t.Fatal("resume is not idempotent")
	}
	quiet := periodic(time.Hour, time.Minute)
	pause(&quiet, ms(time.Minute))
	if resume(&quiet, ms(2*time.Minute)); quiet.Status != statusNew || quiet.DeadlineMS != nil {
		t.Fatal("a heartbeat without pings resumes as new")
	}
}

func TestS10_ST_7_Uptime(t *testing.T) {
	log := []statusSpan{
		{ms(-time.Hour), statusNew},
		{ms(0), statusUp},
		{ms(30 * time.Minute), statusDown},
		{ms(45 * time.Minute), statusPaused},
		{ms(50 * time.Minute), statusUp},
	}
	got := uptime(log, ms(-time.Hour), ms(70*time.Minute), nil)
	if got == nil || *got != 50.0*100/65 {
		t.Fatalf("uptime = %v", got)
	}
	if uptime(log[:1], ms(0), ms(time.Hour), nil) != nil {
		t.Fatal("a window without up or down time has no uptime")
	}
}

func TestS10_PING_4_Excerpt(t *testing.T) {
	if got := excerpt([]byte("  line one\n\tline two\x00\x1b[31m  ")); got != "line one\n\tline two[31m" {
		t.Fatalf("excerpt = %q", got)
	}
	long := excerpt([]byte(strings.Repeat("é", 400)))
	if len(long) > excerptLimit || !strings.HasPrefix(long, "éé") || strings.ContainsRune(long, '�') {
		t.Fatalf("long excerpt: %d bytes", len(long))
	}
	if got := excerpt([]byte{0xff, 'o', 'k'}); got != "�ok" {
		t.Fatalf("invalid UTF-8 = %q", got)
	}
}

func TestS20_UP_2_UptimeLeavesOutDowntimeInsideAWindow(t *testing.T) {
	t.Parallel()
	log := []statusSpan{{TSMS: 0, Status: statusUp}, {TSMS: 60, Status: statusDown}, {TSMS: 80, Status: statusUp}}
	if got := uptime(log, 0, 100, []windows.Span{{From: 50, To: 70}}); got == nil || *got != 80.0*100/90 {
		t.Fatalf("uptime = %v", got)
	}
}
