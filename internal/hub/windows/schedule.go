// Package windows plans maintenance windows and keeps the runs that alerts and uptime look at (Stage 20).
package windows

import (
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// Repetitions of a window.
const (
	Once    = "once"
	Daily   = "daily"
	Weekly  = "weekly"
	Monthly = "monthly"
)

const (
	localLayout = "2006-01-02T15:04"
	maxMinutes  = 7 * 24 * 60
	maxDaily    = 24 * 60
	// searchDays covers the longest gap between two starts, a month.
	searchDays = 40
)

// Schedule says when a window happens: from its first start, in local time of its zone (S20-WIN-1).
type Schedule struct {
	Repeat      string  `json:"repeat"`
	Start       string  `json:"start"`
	TimeZone    string  `json:"time_zone"`
	DurationMin int     `json:"duration_min"`
	Weekdays    []int   `json:"weekdays"` // of a weekly window, 1 Monday to 7 Sunday
	Until       *string `json:"until"`    // the last date a repeating window may start on
}

func (s Schedule) duration() time.Duration { return time.Duration(s.DurationMin) * time.Minute }

func invalid(message string) *httpx.FieldError {
	return &httpx.FieldError{Code: "invalid", Message: message}
}

func durationError(minutes int, repeat string) *httpx.FieldError {
	limit := maxMinutes
	if repeat == Daily {
		limit = maxDaily
	}
	if minutes < 1 || minutes > limit {
		return &httpx.FieldError{Code: "out_of_range", Message: "expected 1 to 10080 minutes, at most 1440 for a daily window"}
	}
	return nil
}

func (s Schedule) check(errs httpx.FieldErrors) {
	if !slices.Contains([]string{Once, Daily, Weekly, Monthly}, s.Repeat) {
		errs.Add("repeat", invalid("expected once, daily, weekly or monthly"))
	}
	// Parse alone also takes an hour of one digit.
	if _, err := time.Parse(localLayout, s.Start); err != nil || len(s.Start) != len(localLayout) {
		errs.Add("start", invalid("expected a local date and time, YYYY-MM-DDTHH:MM"))
	}
	errs.Add("time_zone", httpx.TimeZoneError(s.TimeZone))
	errs.Add("duration_min", durationError(s.DurationMin, s.Repeat))
	if s.Repeat == Weekly && len(s.Weekdays) == 0 {
		errs.Add("weekdays", &httpx.FieldError{Code: "required", Message: "choose at least one weekday"})
	}
	if s.Repeat != Weekly && len(s.Weekdays) != 0 || !distinctWeekdays(s.Weekdays) {
		errs.Add("weekdays", invalid("expected distinct weekdays 1 to 7 of a weekly window"))
	}
	if s.Until != nil {
		if _, err := time.Parse(time.DateOnly, *s.Until); err != nil || s.Repeat == Once {
			errs.Add("until", invalid("expected the last date of a repeating window, YYYY-MM-DD"))
		}
	}
}

func distinctWeekdays(days []int) bool {
	seen := make(map[int]bool, len(days))
	for _, day := range days {
		if day < 1 || day > 7 || seen[day] {
			return false
		}
		seen[day] = true
	}
	return true
}

// Next returns the first start after the given time, false when none is left (S20-WIN-2).
func (s Schedule) Next(after time.Time) (time.Time, bool) {
	loc, err := time.LoadLocation(s.TimeZone)
	if err != nil {
		return time.Time{}, false
	}
	first, err := time.Parse(localLayout, s.Start)
	if err != nil {
		return time.Time{}, false
	}
	local := after.In(loc)
	// Days are counted as UTC midnights, which no clock change moves.
	firstDay := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	if day.Before(firstDay) || s.Repeat == Once {
		day = firstDay
	}
	for range searchDays {
		if s.Until != nil && day.Format(time.DateOnly) > *s.Until {
			return time.Time{}, false
		}
		if s.fallsOn(day, firstDay) {
			if at := localTime(day, first, loc); at.After(after) {
				return at, true
			}
		}
		if s.Repeat == Once {
			break
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}, false
}

func (s Schedule) fallsOn(day, first time.Time) bool {
	switch s.Repeat {
	case Weekly:
		return slices.Contains(s.Weekdays, (int(day.Weekday())+6)%7+1)
	case Monthly:
		last := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		return day.Day() == min(first.Day(), last)
	default:
		return true
	}
}

// localTime is the moment a day reaches the clock time of first; a time that a clock change skips moves forward.
func localTime(day, first time.Time, loc *time.Location) time.Time {
	at := time.Date(day.Year(), day.Month(), day.Day(), first.Hour(), first.Minute(), 0, 0, loc)
	wanted := time.Date(day.Year(), day.Month(), day.Day(), first.Hour(), first.Minute(), 0, 0, time.UTC)
	shown := time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), 0, 0, time.UTC)
	if behind := wanted.Sub(shown); behind > 0 {
		// In some zones time.Date answers a skipped time with the moment before the change.
		at = at.Add(behind)
	}
	return at
}
