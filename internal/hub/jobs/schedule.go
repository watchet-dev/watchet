// Package jobs schedules finite, non-overlapping hub jobs.
package jobs

import (
	"errors"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Schedule yields the first scheduled occurrence after the supplied time.
type Schedule interface {
	Next(after time.Time) time.Time
	String() string
}

type cronSchedule struct {
	cron.Schedule
	expr string
	loc  *time.Location
}

func (s cronSchedule) String() string                 { return s.expr }
func (s cronSchedule) Next(after time.Time) time.Time { return s.Schedule.Next(after.In(s.loc)) }

// Cron parses a five-field cron expression in the supplied location.
func Cron(expr string, loc *time.Location) (Schedule, error) {
	if loc == nil || len(strings.Fields(expr)) != 5 {
		return nil, errors.New("expected a five-field cron expression and a location")
	}
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(expr)
	if err != nil {
		return nil, err
	}
	return cronSchedule{schedule, expr, loc}, nil
}

type interval time.Duration

func (i interval) Next(after time.Time) time.Time {
	if i <= 0 {
		return time.Time{}
	}
	return after.Add(time.Duration(i))
}

func (i interval) String() string { return time.Duration(i).String() }

// Every schedules work at a fixed interval.
func Every(d time.Duration) Schedule { return interval(d) }
