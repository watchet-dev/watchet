package alerttext

import (
	"strconv"
	"time"
)

var languages = text{"English", "русский"}

// Test returns the test notification of a channel (S9-MSG-4); workspace is "" on hub channels.
func (l Locale) Test(workspace string, now time.Time) (title, body string) {
	body = l.t(text{"Watchet can send alerts to this chat.", "Watchet может присылать оповещения в этот чат."})
	if workspace != "" {
		body += "\n" + l.t(workspaceLine, "name", workspace)
	}
	body += "\n" + l.t(text{"Language: {lang}", "Язык: {lang}"}, "lang", l.t(languages)) + "\n" +
		l.t(text{"Time zone: {tz}, now {time}", "Часовой пояс: {tz}, сейчас {time}"}, "tz", l.tz, "time", l.clock(now))
	return l.t(text{"Test notification", "Тестовое уведомление"}), body
}

// SummaryTitle is the title of the message that collects the alerts over a channel's rate limit.
func (l Locale) SummaryTitle() string {
	return l.t(text{"More alerts", "Другие оповещения"})
}

// SummaryPrefix starts the summary's body: "3 more alerts: ".
func (l Locale) SummaryPrefix(n int) string {
	return l.t(text{"{n} more {alerts}: ", "Ещё {n} {alerts}: "}, "n", strconv.Itoa(n),
		"alerts", l.plural(n, [2]string{"alert", "alerts"}, [3]string{"оповещение", "оповещения", "оповещений"}))
}

// OpenLabel is the link to the hub; a message stored before languages existed ("") keeps "Open".
func OpenLabel(lang string) string {
	if lang == "" {
		return "Open"
	}
	return New(lang, "").OpenLabel()
}

// OpenLabel is the locale's link to the hub.
func (l Locale) OpenLabel() string { return l.t(text{"Open in Watchet", "Открыть в Watchet"}) }

// Linked is the bot's reply once a chat is connected; workspace is "" for the hub's own channels.
func (l Locale) Linked(workspace string) string {
	if workspace == "" {
		return l.t(text{
			"Done. Watchet will send alerts about the hub to this chat.",
			"Готово. Watchet будет присылать в этот чат оповещения о хабе.",
		})
	}
	return l.t(text{
		`Done. Watchet will send alerts of the workspace "{name}" to this chat.`,
		"Готово. Watchet будет присылать в этот чат оповещения пространства «{name}».",
	}, "name", workspace)
}

// LinkUsed answers a link that already connected another chat, or this chat before its channel was deleted.
func (l Locale) LinkUsed() string {
	return l.t(text{
		"This link was already used. Create a new one in Watchet.",
		"Эта ссылка уже использована. Создайте новую в Watchet.",
	})
}

// LinkExpired answers a link past its lifetime.
func (l Locale) LinkExpired() string {
	return l.t(text{
		"This link has expired. Create a new one in Watchet.",
		"Срок действия ссылки истёк. Создайте новую в Watchet.",
	})
}

// LinkInvalid answers a code the hub does not know.
func (l Locale) LinkInvalid() string {
	return l.t(text{
		"This link is not valid. Create a new one in Watchet.",
		"Ссылка недействительна. Создайте новую в Watchet.",
	})
}

// LinkLimit answers a link whose workspace has no room for another channel.
func (l Locale) LinkLimit() string {
	return l.t(text{
		"The workspace has reached its channel limit, so this chat was not connected.",
		"В пространстве достигнут лимит каналов, этот чат не подключён.",
	})
}

// LinkForbidden answers a link whose author may no longer add channels.
func (l Locale) LinkForbidden() string {
	return l.t(text{
		"The person who created this link can no longer add channels, so this chat was not connected.",
		"Автор ссылки больше не может добавлять каналы, этот чат не подключён.",
	})
}

// BotHelp answers /start without a code in a private chat.
func (l Locale) BotHelp() string {
	return l.t(text{
		"This bot sends alerts from Watchet. To connect a chat, add a channel in Watchet and open the link it shows.",
		"Этот бот присылает оповещения Watchet. Чтобы подключить чат, добавьте канал в Watchet и откройте ссылку, которую он покажет.",
	})
}
