package clock

import (
	"testing"
	"time"
)

func TestS21_BLK_3_S21_REP_1_DayStart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ zone, day, want string }{
		{"UTC", "2026-01-31", "2026-01-31T00:00:00Z"},
		{"Europe/Berlin", "2026-03-29", "2026-03-28T23:00:00Z"},
		{"America/Santiago", "2026-09-06", "2026-09-06T04:00:00Z"}, // no midnight: 24:00 is 01:00
		{"America/Havana", "2026-03-08", "2026-03-08T05:00:00Z"},
		{"America/Havana", "2026-11-01", "2026-11-01T04:00:00Z"}, // two midnights
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		day, _ := time.Parse(time.DateOnly, tc.day)
		got := DayStart(day.Year(), day.Month(), day.Day(), loc)
		if got.UTC().Format(time.RFC3339) != tc.want || got.Format(time.DateOnly) != tc.day {
			t.Errorf("%s %s: %s, want %s", tc.zone, tc.day, got, tc.want)
		}
	}
}
