package windows

import (
	"testing"
	"time"
)

func at(t *testing.T, zone, local string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	v, err := time.ParseInLocation(localLayout, local, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestS20_WIN_2_NextStart(t *testing.T) {
	until := "2026-03-10"
	for _, tc := range []struct {
		name  string
		s     Schedule
		after string
		want  []string // following starts in the window's zone; "" for none
	}{
		{"once ahead", Schedule{Repeat: Once, Start: "2026-03-05T03:00", TimeZone: "Europe/Berlin"}, "2026-03-01T00:00", []string{"2026-03-05T03:00", ""}},
		{"daily, not before its first start", Schedule{Repeat: Daily, Start: "2026-03-05T03:00", TimeZone: "Europe/Berlin"}, "2026-03-01T00:00", []string{"2026-03-05T03:00", "2026-03-06T03:00"}},
		{"daily, later the same day", Schedule{Repeat: Daily, Start: "2026-01-01T03:00", TimeZone: "Europe/Berlin"}, "2026-03-05T02:59", []string{"2026-03-05T03:00", "2026-03-06T03:00"}},
		{"weekly on its weekdays", Schedule{Repeat: Weekly, Start: "2026-03-04T22:00", TimeZone: "Asia/Tokyo", Weekdays: []int{1, 5}}, "2026-03-04T00:00", []string{"2026-03-06T22:00", "2026-03-09T22:00", "2026-03-13T22:00"}},
		{"monthly on a day some months lack", Schedule{Repeat: Monthly, Start: "2026-01-31T01:00", TimeZone: "UTC"}, "2026-01-31T01:00", []string{"2026-02-28T01:00", "2026-03-31T01:00", "2026-04-30T01:00"}},
		{"until its last date", Schedule{Repeat: Daily, Start: "2026-03-01T03:00", TimeZone: "UTC", Until: &until}, "2026-03-09T04:00", []string{"2026-03-10T03:00", ""}},
		{"a skipped hour moves forward, Berlin", Schedule{Repeat: Daily, Start: "2026-03-01T02:30", TimeZone: "Europe/Berlin"}, "2026-03-28T12:00", []string{"2026-03-29T03:30", "2026-03-30T02:30"}},
		{"a skipped hour moves forward, New York", Schedule{Repeat: Daily, Start: "2026-03-01T02:30", TimeZone: "America/New_York"}, "2026-03-07T12:00", []string{"2026-03-08T03:30", "2026-03-09T02:30"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := at(t, tc.s.TimeZone, tc.after)
			for _, want := range tc.want {
				got, ok := tc.s.Next(now)
				if want == "" {
					if ok {
						t.Fatalf("a start at %v, want none", got)
					}
					return
				}
				if !ok || !got.Equal(at(t, tc.s.TimeZone, want)) {
					t.Fatalf("next after %v = %v %v, want %s", now, got, ok, want)
				}
				now = got
			}
		})
	}
}

func TestS20_WIN_2_RepeatedHourStartsOnce(t *testing.T) {
	for _, zone := range []string{"Europe/Berlin", "America/New_York"} {
		start, day := "2026-10-01T02:30", "2026-10-24T12:00"
		if zone == "America/New_York" {
			start, day = "2026-10-01T01:30", "2026-10-31T12:00"
		}
		s := Schedule{Repeat: Daily, Start: start, TimeZone: zone}
		first, _ := s.Next(at(t, zone, day))
		second, ok := s.Next(first)
		if gap := second.Sub(first); !ok || gap < 23*time.Hour || gap > 25*time.Hour {
			t.Errorf("%s: starts %v and %v", zone, first, second)
		}
	}
}
