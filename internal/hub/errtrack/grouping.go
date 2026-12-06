package errtrack

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
)

const fallbackFingerprint = "0000000000000000000000000000000000000000000000000000000000000000"

var (
	deployPath    = regexp.MustCompile(`(^|/)releases/[^/]+/`)
	projectRoot   = regexp.MustCompile(`^/(?:var/www/[^/]+|srv/[^/]+|home/[^/]+|app)/`)
	moduleVersion = regexp.MustCompile(`@v?[0-9]+(?:\.[0-9]+)*(?:[-+][^/]*)?(?:/|$)`)
	hexBundle     = regexp.MustCompile(`^[0-9a-fA-F]{6,}$`)
	namedBundle   = regexp.MustCompile(`^[A-Za-z0-9_]{8}$`)
	goAnonymous   = regexp.MustCompile(`\.func[0-9]+(?:\.[0-9]+)*$`)
	uuidText      = regexp.MustCompile(`(?i)[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
	hexText       = regexp.MustCompile(`(?i)[0-9a-f]{8,}`)
	emailText     = regexp.MustCompile(`(?i)[a-z0-9.!#$%&'*+/=?^_{}|~-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)+`)
	ipv6Text      = regexp.MustCompile(`(?i)[0-9a-f.]*:[0-9a-f:.]+(?:%[a-z0-9_.-]+)?`)
	ipv4Text      = regexp.MustCompile(`[0-9]+(?:\.[0-9]+){3}`)
	groupURL      = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"']+`)
	isoText       = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}(?:[Tt ]\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:[Zz]|[+-]\d{2}:?\d{2})?)?\b`)
	numberText    = regexp.MustCompile(`[0-9]+`)
	quotedText    = regexp.MustCompile(`"[^"\r\n]*"|'[^'\r\n]*'`)
)

func fingerprint(event Event) string {
	var components []string
	if len(event.Fingerprint) == 0 {
		components = defaultComponents(event)
	} else {
		for _, entry := range event.Fingerprint {
			if defaultEntry(entry) {
				components = append(components, defaultComponents(event)...)
			} else {
				components = append(components, entry)
			}
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(components, "\x00")))
	if sum == ([32]byte{}) {
		return fallbackFingerprint
	}
	return hex.EncodeToString(sum[:])
}

func defaultEntry(s string) bool {
	if !strings.HasPrefix(s, "{{") || !strings.HasSuffix(s, "}}") || len(s) < 4 {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(s[2:len(s)-2]), "default")
}

func defaultComponents(event Event) []string {
	var components []string
	for _, exception := range event.Exceptions {
		components = append(components, firstString(exception.Type, "Error"))
		if len(exception.Frames) == 0 {
			components = append(components, groupMessage(exception.Value))
			continue
		}
		inApp := false
		for _, frame := range exception.Frames {
			inApp = inApp || frame.InApp
		}
		count := 0
		for i := len(exception.Frames) - 1; i >= 0 && count < 5; i-- {
			f := exception.Frames[i]
			if inApp && !f.InApp {
				continue
			}
			components = append(components, frameModule(firstString(f.Module, f.Filename, f.AbsPath))+":"+frameFunction(f.Function))
			count++
		}
	}
	if len(components) > 0 {
		return components
	}
	if event.Message != "" {
		return []string{groupMessage(firstString(event.messageTemplate, event.Message))}
	}
	return []string{"watchet:fallback:" + firstString(event.Culprit, "unknown")}
}

func frameModule(s string) string {
	s = strings.ReplaceAll(s, "\\", "/")
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			s = u.Path
		}
	}
	s = beforeQueryOrFragment(s)
	s = deployPath.ReplaceAllString(s, "${1}")
	s = projectRoot.ReplaceAllString(s, "")
	s = moduleVersion.ReplaceAllStringFunc(s, func(part string) string {
		if strings.HasSuffix(part, "/") {
			return "/"
		}
		return ""
	})
	return stripBundleHash(s)
}

func stripBundleHash(s string) string {
	dir, filename := path.Split(s)
	ext := path.Ext(filename)
	stem := strings.TrimSuffix(filename, ext)
	sep := strings.LastIndexAny(stem, ".-")
	if ext != "" && sep > 0 && bundleHash(stem[sep+1:]) {
		return dir + stem[:sep] + ext
	}
	return s
}

func bundleHash(s string) bool {
	if hexBundle.MatchString(s) {
		return true
	}
	if !namedBundle.MatchString(s) {
		return false
	}
	var upper, lower bool
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
		upper = upper || unicode.IsUpper(r)
		lower = lower || unicode.IsLower(r)
	}
	return upper && lower
}

func frameFunction(s string) string {
	for {
		start := strings.Index(s, "{closure:")
		if start < 0 {
			break
		}
		end := closingBrace(s, start)
		if end < 0 {
			break
		}
		s = s[:start] + "{closure}" + s[end+1:]
	}
	s = strings.ReplaceAll(s, "Object.<anonymous>", "<anonymous>")
	return goAnonymous.ReplaceAllString(s, "")
}

func closingBrace(s string, start int) int {
	depth := 0
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func groupMessage(s string) string {
	s = uuidText.ReplaceAllString(s, "<uuid>")
	s = hexText.ReplaceAllString(s, "<hex>")
	s = maskContact(s)
	s = groupURL.ReplaceAllStringFunc(s, beforeQueryOrFragment)
	s = isoText.ReplaceAllString(s, "<ts>")
	s = numberText.ReplaceAllString(s, "<n>")
	s = quotedText.ReplaceAllStringFunc(s, func(value string) string {
		if len([]rune(value)) > 34 {
			return "<str>"
		}
		return value
	})
	return cutBytes(strings.Join(strings.Fields(s), " "), 512)
}

func beforeQueryOrFragment(s string) string {
	if sep := strings.IndexAny(s, "?#"); sep >= 0 {
		return s[:sep]
	}
	return s
}

func maskContact(s string) string {
	s = emailText.ReplaceAllString(s, "<email>")
	s = ipv6Text.ReplaceAllStringFunc(s, maskAddress)
	return ipv4Text.ReplaceAllStringFunc(s, maskAddress)
}

func maskAddress(s string) string {
	address := strings.TrimRight(s, ".")
	a, err := netip.ParseAddr(address)
	if withoutColon, found := strings.CutSuffix(address, ":"); err != nil && found {
		address = strings.TrimRight(withoutColon, ".")
		a, err = netip.ParseAddr(address)
	}
	if err == nil && a.IsValid() {
		return "<ip>" + s[len(address):]
	}
	return s
}
