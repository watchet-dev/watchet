package alerttext

import "time"

// The texts of the Telegram buttons on an alert and of their answers (S16-TG-1…5).

// AckButton is the label of the button that acknowledges an incident.
func (l Locale) AckButton() string { return l.t(text{"✅ Acknowledge", "✅ Принять"}) }

// MuteButton is the label of the button that mutes an incident's object for some hours.
func (l Locale) MuteButton(hours int) string { return "🔕 " + l.unit(hours, "h") }

// The marks that start the lines AckedBy and MutedBy add to an alert, in every language.
const (
	AckedMark = "✅ "
	MutedMark = "🔕 "
)

// AckedBy is the line an alert gets once someone acknowledged it with its button.
func (l Locale) AckedBy(who string) string {
	return AckedMark + l.t(text{"Acknowledged by {who}", "Принят: {who}"}, "who", who)
}

// MutedBy is the line an alert gets once someone muted its object with a button; until is shown in the channel's
// time zone, with its day when it is not the day of now. A later mute replaces it.
func (l Locale) MutedBy(until, now time.Time, who string) string {
	return MutedMark + l.t(text{"Muted until {time} by {who}", "Без уведомлений до {time}: {who}"},
		"time", l.stamp(until, now), "who", who)
}

// AckDone answers a press that acknowledged the incident.
func (l Locale) AckDone() string { return l.t(text{"Acknowledged", "Инцидент принят"}) }

// AckAlready answers a press on an incident acknowledged before.
func (l Locale) AckAlready() string {
	return l.t(text{"Already acknowledged", "Инцидент уже принят"})
}

// MuteDone answers a press that muted the incident's object.
func (l Locale) MuteDone(until, now time.Time) string {
	return l.t(text{"Muted until {time}", "Уведомления заглушены до {time}"}, "time", l.stamp(until, now))
}

// MuteAlready answers a press whose mute would end before the current one.
func (l Locale) MuteAlready(until, now time.Time) string {
	return l.t(text{"Already muted until {time}", "Уже заглушено до {time}"}, "time", l.stamp(until, now))
}

// PressResolved answers a press after the incident resolved.
func (l Locale) PressResolved() string {
	return l.t(text{"Incident already resolved", "Инцидент уже закрыт"})
}

// PressRefused answers a press that does not count: another chat, a copy of the message, another bot.
func (l Locale) PressRefused() string {
	return l.t(text{"This button does not work here", "Эта кнопка здесь не работает"})
}
