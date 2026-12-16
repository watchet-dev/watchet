package telegram

import (
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

const markdownSpecial = "_*[]()~`>#+-=|{}.!\\"

// Render formats an alert as Telegram MarkdownV2, bounded to 4096 UTF-16 units.
func Render(m notify.Message) string {
	const limit = 4096
	prefix := icon(m) + " *"
	title, titleUnits, titleCut := escape(m.Title, markdownSpecial, limit-units(prefix)-2)
	if titleCut {
		return prefix + title + "*…"
	}
	heading := prefix + title + "*"
	suffix := ""
	if m.URL != "" {
		label, _, _ := escape(alerttext.OpenLabel(m.Lang), markdownSpecial, limit)
		link, _, cut := escape(m.URL, ")\\", limit)
		if !cut {
			suffix = "\n[" + label + "](" + link + ")"
		}
	}
	remaining := limit - units(prefix) - titleUnits - 1
	body := m.Body
	if body != "" {
		body = "\n" + body
	}
	escaped, _, cut := escape(body, markdownSpecial, remaining-units(suffix))
	if !cut && (m.URL == "" || suffix != "") && remaining >= units(suffix) {
		return heading + escaped + suffix
	}
	// Keep the heading and the escape sequences intact. A partial link is invalid.
	escaped, _, _ = escape(body, markdownSpecial, remaining-1)
	return heading + escaped + "…"
}

func icon(m notify.Message) string {
	switch m.Event {
	case "opened", "escalated":
		switch m.Severity {
		case alerting.Critical:
			return "🔴"
		case alerting.Warning:
			return "🟠"
		default:
			return "🔵"
		}
	case "resolved":
		return "✅"
	case "reminder":
		return "🔁"
	case "test":
		return "🧪"
	case "summary":
		return "📋"
	default:
		return "ℹ️"
	}
}

func units(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}

func escape(s, special string, limit int) (string, int, bool) {
	var escaped strings.Builder
	used := 0
	for _, r := range s {
		cost := 1
		if r > 0xffff {
			cost++
		}
		needsEscape := strings.ContainsRune(special, r)
		if needsEscape {
			cost++
		}
		if used+cost > limit {
			return escaped.String(), used, true
		}
		if needsEscape {
			escaped.WriteByte('\\')
		}
		escaped.WriteRune(r)
		used += cost
	}
	return escaped.String(), used, false
}
