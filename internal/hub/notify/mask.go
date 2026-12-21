package notify

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// shortMask is the length below which a value is masked only where it stands alone: a header value of 1 or a
// one-letter topic would otherwise turn `HTTP 401` into `HTTP 40***`.
const shortMask = 4

// Mask returns a function that replaces every value in a text with ***. A value shorter than four characters is
// replaced only where no letter or digit touches it.
func Mask(values ...string) func(string) string {
	var long, short []string
	for _, v := range values {
		switch {
		case v == "":
		case len(v) >= shortMask:
			long = append(long, v)
		default:
			short = append(short, v)
		}
	}
	// The longest value first, so a value inside another one does not split it.
	slices.SortFunc(long, func(a, b string) int { return len(b) - len(a) })
	slices.SortFunc(short, func(a, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, len(long)*2)
	for _, v := range long {
		pairs = append(pairs, v, "***")
	}
	replacer := strings.NewReplacer(pairs...)
	return func(text string) string {
		text = replacer.Replace(text)
		for _, v := range short {
			text = maskAlone(text, v)
		}
		return text
	}
}

func maskAlone(text, value string) string {
	var b strings.Builder
	start := 0
	for from := 0; ; {
		i := strings.Index(text[from:], value)
		if i < 0 {
			break
		}
		i += from
		end := i + len(value)
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !wordRune(before) && !wordRune(after) {
			b.WriteString(text[start:i])
			b.WriteString("***")
			start = end
		}
		from = end
	}
	b.WriteString(text[start:])
	return b.String()
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
