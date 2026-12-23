package status

import (
	"testing"
	"time"
)

// Summer time begins at midnight in Santiago, so 6 September 2026 has no 00:00.
func TestS21_BLK_3_EachDayOnce(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	days := LastDays(time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC), 4, loc)
	for i, want := range []string{"2026-09-05", "2026-09-06", "2026-09-07", "2026-09-08"} {
		if got := EmptyDays(days)[i].Day; got != want {
			t.Errorf("day %d is %s, want %s", i, got, want)
		}
	}
	if at := time.Date(2026, 9, 6, 3, 30, 0, 0, time.UTC); DayIndex(days, at) != 0 {
		t.Errorf("23:30 of the 5th falls on day %d", DayIndex(days, at))
	}
}
