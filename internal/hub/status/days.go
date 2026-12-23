package status

import (
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// LastDays returns when each of the last count days of a zone began, today last.
func LastDays(now time.Time, count int, loc *time.Location) []time.Time {
	year, month, day := now.In(loc).Date()
	out := make([]time.Time, count)
	for i := range out {
		out[i] = clock.DayStart(year, month, day-count+1+i, loc)
	}
	return out
}

// DayIndex returns which of the days a moment falls on, -1 when it is before them.
func DayIndex(days []time.Time, at time.Time) int {
	n := len(days) - 1
	for n >= 0 && at.Before(days[n]) {
		n--
	}
	return n
}

// EmptyDays names the days for a source to fill.
func EmptyDays(days []time.Time) []Day {
	out := make([]Day, len(days))
	for i, start := range days {
		out[i].Day = start.Format(time.DateOnly)
	}
	return out
}
