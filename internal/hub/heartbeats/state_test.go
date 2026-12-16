package heartbeats

import (
	"strings"
	"testing"
	"time"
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
	got := uptime(log, ms(-time.Hour), ms(70*time.Minute))
	if got == nil || *got != 50.0*100/65 {
		t.Fatalf("uptime = %v", got)
	}
	if uptime(log[:1], ms(0), ms(time.Hour)) != nil {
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
