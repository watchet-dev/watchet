// Package alerttext holds the texts of alert notifications and of the hub's Telegram bot, in English and
// Russian, with times and durations in a channel's time zone (S9-MSG-2…5).
package alerttext

import (
	"strconv"
	"strings"
	"time"
)

// Locale is the language and time zone of one channel.
type Locale struct {
	lang string
	tz   string
	zone *time.Location
}

// New returns a locale; a language other than Russian reads as English and an unknown zone as UTC.
func New(lang, tz string) Locale {
	if lang != "ru" {
		lang = "en"
	}
	zone, err := time.LoadLocation(tz)
	if err != nil || tz == "" || tz == "Local" {
		zone, tz = time.UTC, "UTC"
	}
	return Locale{lang: lang, tz: tz, zone: zone}
}

// TelegramLang maps a Telegram user's language_code to a hub language.
func TelegramLang(code string) string {
	if code == "ru" || strings.HasPrefix(code, "ru-") {
		return "ru"
	}
	return "en"
}

// Lang is the locale's language, "en" or "ru".
func (l Locale) Lang() string { return l.lang }

type text struct{ en, ru string }

// t picks the locale's form and fills {key} placeholders from pairs of key and value.
func (l Locale) t(s text, pairs ...string) string {
	out := s.en
	if l.lang == "ru" {
		out = s.ru
	}
	if len(pairs) == 0 {
		return out
	}
	replace := make([]string, 0, len(pairs))
	for i := 0; i+1 < len(pairs); i += 2 {
		replace = append(replace, "{"+pairs[i]+"}", pairs[i+1])
	}
	return strings.NewReplacer(replace...).Replace(out)
}

var monthsRU = [...]string{"янв", "фев", "мар", "апр", "мая", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"}

func (l Locale) clock(at time.Time) string { return at.In(l.zone).Format("15:04") }

func (l Locale) day(at time.Time) string {
	at = at.In(l.zone)
	if l.lang == "ru" {
		return strconv.Itoa(at.Day()) + " " + monthsRU[at.Month()-1]
	}
	return at.Format("2 Jan")
}

func (l Locale) sameDay(a, b time.Time) bool {
	a, b = a.In(l.zone), b.In(l.zone)
	return a.YearDay() == b.YearDay() && a.Year() == b.Year()
}

// stamp is the time of day, with the day before it when it is not the day of ref.
func (l Locale) stamp(at, ref time.Time) string {
	if l.sameDay(at, ref) {
		return l.clock(at)
	}
	return l.day(at) + " " + l.clock(at)
}

// span is "14:05–14:12 (7 min)", or with both days when they differ.
func (l Locale) span(start, end time.Time) string {
	period := l.clock(start) + "–" + l.clock(end)
	if !l.sameDay(start, end) {
		period = l.day(start) + " " + l.clock(start) + " – " + l.day(end) + " " + l.clock(end)
	}
	return period + " (" + l.duration(end.Sub(start)) + ")"
}

var units = map[string]text{
	"s": {"{n} s", "{n} с"}, "min": {"{n} min", "{n} мин"}, "h": {"{n} h", "{n} ч"}, "d": {"{n} d", "{n} д"},
}

func (l Locale) unit(n int, name string) string { return l.t(units[name], "n", strconv.Itoa(n)) }

// duration reads "45 s", "5 min", "2 h 10 min", "3 d 4 h"; a zero second part is left out.
func (l Locale) duration(d time.Duration) string {
	if d < time.Minute {
		return l.unit(int(max(0, d/time.Second)), "s")
	}
	minutes := int(d / time.Minute)
	days, hours := minutes/(24*60), minutes/60%24
	minutes %= 60
	switch {
	case days > 0 && hours > 0:
		return l.unit(days, "d") + " " + l.unit(hours, "h")
	case days > 0:
		return l.unit(days, "d")
	case hours > 0 && minutes > 0:
		return l.unit(hours, "h") + " " + l.unit(minutes, "min")
	case hours > 0:
		return l.unit(hours, "h")
	default:
		return l.unit(minutes, "min")
	}
}

// plural picks the Russian form for n (one, few, many); English uses one for 1 and many otherwise.
func (l Locale) plural(n int, en [2]string, ru [3]string) string {
	if l.lang != "ru" {
		if n == 1 {
			return en[0]
		}
		return en[1]
	}
	n = max(n, -n)
	switch {
	case n%10 == 1 && n%100 != 11:
		return ru[0]
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return ru[1]
	default:
		return ru[2]
	}
}

// number writes a decimal as the locale does: a comma in Russian.
func (l Locale) number(s string) string {
	if l.lang == "ru" {
		return strings.ReplaceAll(s, ".", ",")
	}
	return s
}

func (l Locale) bytes(n int64) string {
	names := [...]text{{"B", "Б"}, {"KB", "КБ"}, {"MB", "МБ"}, {"GB", "ГБ"}, {"TB", "ТБ"}}
	value, unit := float64(n), 0
	for value >= 1024 && unit < len(names)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return strconv.FormatInt(n, 10) + " " + l.t(names[0])
	}
	return l.number(strconv.FormatFloat(value, 'f', 1, 64)) + " " + l.t(names[unit])
}

// date is a calendar date with its year, read in its own zone: "19 Dec 2026".
func (l Locale) date(at time.Time) string {
	if l.lang == "ru" {
		return strconv.Itoa(at.Day()) + " " + monthsRU[at.Month()-1] + " " + strconv.Itoa(at.Year())
	}
	return at.Format("2 Jan 2006")
}
