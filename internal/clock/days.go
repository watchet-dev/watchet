package clock

import "time"

// DayStart returns the first instant of a calendar day in a zone. time.Date alone answers with the evening before where
// summer time begins at midnight, and may answer with the second midnight where it ends there.
func DayStart(year int, month time.Month, day int, loc *time.Location) time.Time {
	at := time.Date(year, month, day, 0, 0, 0, 0, loc)
	today := time.Date(year, month, day, 12, 0, 0, 0, loc).Day()
	if at.Day() != today {
		_, at = at.ZoneBounds()
	}
	if earlier := at.Add(-time.Hour); earlier.Day() == today {
		return earlier
	}
	return at
}
