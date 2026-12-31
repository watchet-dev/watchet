package alerttext

import (
	"strings"
	"time"
)

// Alert is what one notification says, before a channel's language.
type Alert struct {
	Event     string // opened, escalated, reminder, resolved or point
	Kind      string
	Name      string // the source's name
	Detail    string // the source's sub-object, such as a container
	Workspace string // "" on hub channels
	Severity  string
	Reason    string
	Started   time.Time
	At        time.Time
}

var (
	workspaceLine = text{"Workspace: {name}", "Пространство: {name}"}
	reasonLine    = text{"Reason: {reason}", "Причина: {reason}"}
	sinceLine     = text{"Since {time}", "С {time}"}
	stillOpen     = text{"Still open", "Всё ещё не решено"}
	escalatedLine = text{"Severity raised to {severity}", "Важность повышена: {severity}"}
	wasDown       = text{"Was down {span}", "Не работал {span}"}
	lasted        = text{"Lasted {span}", "Длилось {span}"}
	wasOpen       = text{"Was open {span}", "Было открыто {span}"}
	closedTitle   = text{"{name}: alert closed", "{name}: оповещение закрыто"}
	closedDetail  = text{"{detail} on {name}: alert closed", "{detail} на {name}: оповещение закрыто"}
	severities    = map[string]text{
		"info": {"info", "информация"}, "warning": {"warning", "предупреждение"}, "critical": {"critical", "критично"},
	}
)

// Message returns the title and the body lines of an alert (S9-MSG-2).
func (l Locale) Message(a Alert) (title, body string) {
	if a.Name == "" {
		a.Name = a.Kind
	}
	k := phrasesOf(a.Kind)
	if a.Kind == hubHealth && a.Detail != "" {
		k = componentHealth
		if name, ok := components[a.Detail]; ok {
			a.Detail = l.t(name)
		}
	}
	fill := func(s text) string { return l.t(s, "name", a.Name, "detail", a.Detail, "kind", a.Kind) }
	reason, class := l.reason(a.Reason)
	var lines []string
	if a.Workspace != "" {
		lines = append(lines, l.t(workspaceLine, "name", a.Workspace))
	}
	switch a.Event {
	case "resolved":
		if class == closing {
			title = fill(closedTitle)
			if a.Detail != "" {
				title = fill(closedDetail)
			}
			lines = append(lines, reason, l.t(wasOpen, "span", l.span(a.Started, a.At)))
			break
		}
		title = fill(k.recovery)
		period := lasted
		if k.down {
			period = wasDown
		}
		lines = append(lines, l.t(period, "span", l.span(a.Started, a.At)))
		if class == shown && reason != "" {
			lines = append(lines, reason)
		}
	case "point":
		title = fill(k.notice)
		if reason != "" {
			lines = append(lines, reason)
		}
	default:
		title = fill(k.problem)
		switch a.Event {
		case "reminder":
			lines = append(lines, l.t(stillOpen))
		case "escalated":
			lines = append(lines, l.t(escalatedLine, "severity", l.t(severities[a.Severity])))
		}
		if reason != "" {
			lines = append(lines, l.t(reasonLine, "reason", reason))
		}
		since := l.stamp(a.Started, a.At)
		if d := a.At.Sub(a.Started); d >= time.Minute {
			since += " (" + l.duration(d) + ")"
		}
		lines = append(lines, l.t(sinceLine, "time", since))
	}
	return title, strings.Join(lines, "\n")
}
