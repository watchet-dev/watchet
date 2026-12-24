package reports

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/sites"
)

// textLimit keeps a message within what every channel shows whole: Telegram lets the text of a file have 1024 characters,
// the link and the escapes of its markup among them.
const textLimit = 750

// worstShown is how many sites a summary names.
const worstShown = 3

type words struct{ title, overall, none, noData, down, outages, more, date string }

var languages = map[string]words{
	"en": {
		title: "Uptime report: %s, %s to %s", overall: "Uptime of all sites: %s", none: "No site was down.", noData: "no data",
		down: "down %s", outages: "outages: %d", more: "%d more in the full report", date: "2 Jan 2006",
	},
	"ru": {
		title: "Отчёт о доступности: %s, %s – %s", overall: "Доступность всех сайтов: %s", none: "Ни один сайт не падал.", noData: "нет данных",
		down: "простой %s", outages: "сбоев: %d", more: "ещё %d в полном отчёте", date: "02.01.2006",
	},
}

func (w words) percent(value *float64, lang string) string {
	if value == nil {
		return w.noData
	}
	text := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(*value, 'f', 3, 64), "0"), ".")
	if lang == "ru" {
		return strings.Replace(text, ".", ",", 1) + " %"
	}
	return text + "%"
}

func duration(seconds int64, lang string) string {
	units := [3]string{"d", "h", "min"}
	if lang == "ru" {
		units = [3]string{"д", "ч", "мин"}
	}
	minutes := (seconds + 59) / 60
	var parts []string
	for i, n := range []int64{minutes / 1440, minutes / 60 % 24, minutes % 60} {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, units[i]))
		}
	}
	return strings.Join(parts, " ")
}

func (w words) line(s sites.SLA, lang string) string {
	text := s.Name + ": " + w.percent(s.Uptime, lang)
	if s.DownS > 0 {
		text += ", " + fmt.Sprintf(w.down, duration(s.DownS, lang))
	}
	if s.Outages > 0 {
		text += ", " + fmt.Sprintf(w.outages, s.Outages)
	}
	return text
}

// Text words a report for a message: every site, or for a summary the worst ones; what does not fit is counted
// (S21-SCH-3).
func (r Report) Text(name, lang string, p Period, summary bool) (title, body string) {
	w, ok := languages[lang]
	if !ok {
		w, lang = languages["en"], "en"
	}
	title = fmt.Sprintf(w.title, name, p.From.Format(w.date), p.last().Format(w.date))
	body = fmt.Sprintf(w.overall, w.percent(r.Uptime, lang))
	shown := r.Sites
	if summary {
		shown = nil
		for _, s := range r.Sites {
			if s.DownS > 0 && len(shown) < worstShown {
				shown = append(shown, s)
			}
		}
		if len(shown) == 0 && r.Uptime != nil {
			body += "\n" + w.none
		}
	}
	for i, s := range shown {
		line := "\n" + w.line(s, lang)
		if len([]rune(title+body+line)) > textLimit {
			return title, body + "\n" + fmt.Sprintf(w.more, len(shown)-i)
		}
		body += line
	}
	return title, body
}

// LastPeriod is the last whole week, Monday to Sunday, or month before a moment (S21-SCH-1).
func LastPeriod(period string, at time.Time) Period {
	year, month, day := at.Date()
	if period == Week {
		monday := day - (int(at.Weekday())+6)%7
		return Period{clock.DayStart(year, month, monday-7, at.Location()), clock.DayStart(year, month, monday, at.Location())}
	}
	return Period{clock.DayStart(year, month-1, 1, at.Location()), clock.DayStart(year, month, 1, at.Location())}
}

// nextSending is the first time after a moment that falls on the hour of a day after a period.
func nextSending(period string, hour int, after time.Time) time.Time {
	year, month, day := after.Date()
	if period == Week {
		day -= (int(after.Weekday()) + 6) % 7
	} else {
		day = 1
	}
	at := hourOf(year, month, day, hour, after.Location())
	for !at.After(after) {
		if period == Week {
			day += 7
		} else {
			month++
		}
		at = hourOf(year, month, day, hour, after.Location())
	}
	return at
}

// hourOf is an hour of a day, never of the day before: some days have no midnight.
func hourOf(year int, month time.Month, day, hour int, loc *time.Location) time.Time {
	at, start := time.Date(year, month, day, hour, 0, 0, 0, loc), clock.DayStart(year, month, day, loc)
	if at.Before(start) {
		return start
	}
	return at
}

// nextAfterChange is when a changed schedule sends next. A period it still had to send is not lost: when the new hour
// has passed, its report goes out at once (S21-SCH-2).
func nextAfterChange(old Schedule, in Input, now time.Time, loc *time.Location) (int64, error) {
	if old.Period == in.Period && old.Hour == in.Hour && old.TimeZone == in.TimeZone {
		return old.NextMS, nil
	}
	next := nextSending(in.Period, in.Hour, now.In(loc))
	if old.Period != in.Period {
		return next.UnixMilli(), nil
	}
	was, err := time.LoadLocation(old.TimeZone)
	if err != nil {
		return 0, err
	}
	later := func(next time.Time, loc *time.Location) bool {
		return LastPeriod(in.Period, next.In(loc)).From.After(LastPeriod(in.Period, now.In(loc)).From)
	}
	if !later(time.UnixMilli(old.NextMS), was) && later(next, loc) {
		next = now
	}
	return next.UnixMilli(), nil
}
