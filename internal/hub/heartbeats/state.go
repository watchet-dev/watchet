// Package heartbeats monitors jobs that report to the hub: each run calls the heartbeat's ping URL, and a run that
// does not report in time or reports a failure opens an incident (Stage 10). The hub's own outgoing dead-man's
// switch is the separate package heartbeat.
package heartbeats

import (
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

const (
	statusNew    = "new"
	statusUp     = "up"
	statusDown   = "down"
	statusPaused = "paused"

	kindStart   = "start"
	kindSuccess = "success"
	kindFail    = "fail"

	periodSchedule = "period"
	cronSchedule   = "cron"

	sourceType = "heartbeat"
	alertKind  = "heartbeat_down"

	// earlyWindow is how long before a cron occurrence a run may report and still count as that occurrence: the
	// job's clock may run ahead of the hub's (S10-ST-9). It is not longer than the shortest grace.
	earlyWindow = time.Minute
)

// Schedule is when a heartbeat expects its successes and how late they may be.
type Schedule struct {
	Kind     string `json:"schedule_kind"`
	PeriodS  int    `json:"period_s"`
	Cron     string `json:"cron"`
	TimeZone string `json:"time_zone"`
	GraceS   int    `json:"grace_s"`
}

// next returns the first schedule point after the anchor, or zero when there is none.
func (s Schedule) next(anchor time.Time) time.Time {
	if s.Kind == periodSchedule {
		return anchor.Add(time.Duration(s.PeriodS) * time.Second)
	}
	zone, err := time.LoadLocation(s.TimeZone)
	if err != nil || s.TimeZone == "" {
		return time.Time{}
	}
	schedule, err := jobs.Cron(s.Cron, zone)
	if err != nil {
		return time.Time{}
	}
	due := schedule.Next(anchor)
	if hour := strings.Fields(s.Cron)[1]; !strings.HasPrefix(hour, "*") {
		for !due.IsZero() && repeated(due) {
			due = schedule.Next(due)
		}
	}
	return due
}

// repeated reports whether t is in the second pass of an hour that a clock change set back. A cron daemon does not
// run a job with a fixed hour again in it (S10-ST-8).
func repeated(t time.Time) bool {
	start, _ := t.ZoneBounds()
	if start.IsZero() {
		return false
	}
	_, before := start.Add(-time.Second).Zone()
	_, now := t.Zone()
	return t.Sub(start) < time.Duration(before-now)*time.Second
}

// anchor is the point the schedule continues from after a success at now of a run that began at begun: now, or the
// cron occurrence the run was slightly early for (S10-ST-9).
func (s Schedule) anchor(begun, now int64) int64 {
	if s.Kind != cronSchedule {
		return now
	}
	due := s.next(time.UnixMilli(begun).Add(-earlyWindow))
	if due.IsZero() || due.Sub(time.UnixMilli(begun)) > earlyWindow {
		return now
	}
	return max(now, due.UnixMilli())
}

func (s Schedule) grace() int64 { return int64(s.GraceS) * 1000 }

// State is what pings, deadlines, pauses and schedule changes move.
type State struct {
	Status         string
	StatusSinceMS  int64
	AnchorMS       int64
	RunStartedMS   *int64
	DeadlineMS     *int64
	LastPingMS     *int64
	LastPingKind   string
	LastDurationMS *int64
}

// Heartbeat is one stored monitor.
type Heartbeat struct {
	ID, WorkspaceID, Name string
	Schedule
	MutedUntilMS     *int64
	GroupID          *string
	Created, Updated int64
	State
	token string  // the sealed envelope of the ping token
	rid   *string // of the request that creates the heartbeat, not read back
}

// change is what a state transition asks of the alert engine and the status log.
type change struct {
	open, resolve, logged bool
	reason                string
}

func setStatus(h *Heartbeat, status string, now int64) bool {
	if h.Status == status {
		return false
	}
	h.Status, h.StatusSinceMS = status, now
	return true
}

// deadlines returns when the open run and the schedule become overdue, zero for none (S10-ST-2, S10-ST-3).
func deadlines(h Heartbeat) (run, schedule int64) {
	if h.Status != statusNew && h.Status != statusUp {
		return 0, 0
	}
	if h.RunStartedMS != nil {
		run = *h.RunStartedMS + h.grace()
	}
	if h.Status == statusUp {
		if due := h.next(time.UnixMilli(h.AnchorMS)); !due.IsZero() {
			schedule = due.UnixMilli() + h.grace()
		}
	}
	return run, schedule
}

func deadline(h Heartbeat) *int64 {
	run, schedule := deadlines(h)
	switch {
	case run == 0 && schedule == 0:
		return nil
	case run == 0:
		return &schedule
	case schedule == 0:
		return &run
	}
	first := min(run, schedule)
	return &first
}

// nextDue is when the schedule expects the next success, for display.
func nextDue(h Heartbeat) *int64 {
	if h.Status != statusUp {
		return nil
	}
	due := h.next(time.UnixMilli(h.AnchorMS))
	if due.IsZero() {
		return nil
	}
	ms := due.UnixMilli()
	return &ms
}

func failureReason(excerpt string) string {
	if excerpt == "" {
		return "failure reported"
	}
	return "failure reported: " + excerpt
}

// applyPing records an accepted ping and returns the duration of the run it closes (S10-ST-1, S10-PING-6).
func applyPing(h *Heartbeat, kind, excerpt string, now int64) (*int64, change) {
	h.LastPingMS, h.LastPingKind = &now, kind
	if h.Status == statusPaused {
		return nil, change{}
	}
	var duration *int64
	if kind != kindStart && h.RunStartedMS != nil {
		d := max(0, now-*h.RunStartedMS)
		duration = &d
	}
	var c change
	switch kind {
	case kindStart:
		h.RunStartedMS = &now
	case kindSuccess:
		begun := now
		if h.RunStartedMS != nil {
			begun = *h.RunStartedMS
		}
		h.RunStartedMS, h.AnchorMS = nil, h.anchor(begun, now)
		c.resolve, c.reason = h.Status == statusDown, "ping received"
		c.logged = setStatus(h, statusUp, now)
	case kindFail:
		h.RunStartedMS, h.AnchorMS = nil, now
		c.open, c.reason = true, failureReason(excerpt)
		c.logged = setStatus(h, statusDown, now)
	}
	if duration != nil {
		h.LastDurationMS = duration
	}
	h.DeadlineMS = deadline(*h)
	return duration, c
}

// expire takes a heartbeat whose deadline has passed down, or reports false when none has (S10-ST-2, S10-ST-3).
func expire(h *Heartbeat, now int64) (change, bool) {
	run, schedule := deadlines(*h)
	var reason string
	switch {
	case run != 0 && run <= now:
		reason = "run did not finish"
	case schedule != 0 && schedule <= now:
		due := time.UnixMilli(schedule - h.grace()).UTC()
		reason = "missed: no ping by " + due.Format("2006-01-02 15:04") + " UTC"
	default:
		return change{}, false
	}
	h.RunStartedMS = nil
	logged := setStatus(h, statusDown, now)
	h.DeadlineMS = nil
	return change{open: true, logged: logged, reason: reason}, true
}

// pause stops deadlines; the caller resolves the open incidents (S10-ST-5).
func pause(h *Heartbeat, now int64) bool {
	if h.Status == statusPaused {
		return false
	}
	h.RunStartedMS, h.DeadlineMS = nil, nil
	return setStatus(h, statusPaused, now)
}

// resume restarts the schedule from now: up after an earlier ping, new before the first one (S10-ST-5).
func resume(h *Heartbeat, now int64) bool {
	if h.Status != statusPaused {
		return false
	}
	status := statusNew
	if h.LastPingKind != "" {
		status = statusUp
	}
	setStatus(h, status, now)
	h.AnchorMS = now
	h.DeadlineMS = deadline(*h)
	return true
}

// rearm restarts the schedule from now after a schedule change, or without the open run when the workspace
// becomes active again (S10-ST-2).
func rearm(h *Heartbeat, now int64, dropRun bool) {
	if h.Status == statusPaused {
		return
	}
	if dropRun {
		h.RunStartedMS = nil
	}
	h.AnchorMS = now
	h.DeadlineMS = deadline(*h)
}

// statusSpan is one entry of the status log.
type statusSpan struct {
	TSMS   int64
	Status string
}

// tally is how long a heartbeat was up, up or down outside maintenance, and down inside it, in milliseconds.
type tally struct{ up, counted, maint int64 }

func (t tally) pct() *float64 {
	if t.counted == 0 {
		return nil
	}
	pct := float64(t.up) * 100 / float64(t.counted)
	return &pct
}

// uptime is the share of up time in the up or down time of [from, to) (S10-ST-7).
func uptime(log []statusSpan, from, to int64, covered []windows.Span) *float64 {
	return tallyLog(log, from, to, covered).pct()
}

// tallyLog adds up [from, to); log holds the last entry before from, then every later one in order.
func tallyLog(log []statusSpan, from, to int64, covered []windows.Span) (t tally) {
	for i, entry := range log {
		start, end := max(entry.TSMS, from), to
		if i+1 < len(log) {
			end = min(log[i+1].TSMS, to)
		}
		if end <= start || entry.Status != statusUp && entry.Status != statusDown {
			continue
		}
		if entry.Status == statusUp {
			t.up += end - start
			t.counted += end - start
			continue
		}
		// Downtime inside a maintenance window counts neither way (S20-UP-2).
		maint := windows.Overlap(covered, start, end)
		t.maint += maint
		t.counted += end - start - maint
	}
	return t
}
