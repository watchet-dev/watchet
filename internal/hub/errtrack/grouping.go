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

const (
	fallbackFingerprint = "0000000000000000000000000000000000000000000000000000000000000000"
	// inlinePage and onlyHash stand for a file whose name says nothing about the code in it.
	inlinePage = "<page>"
	onlyHash   = "<hash>"
)

var (
	deployPath    = regexp.MustCompile(`(^|/)releases/[^/]+/`)
	projectRoot   = regexp.MustCompile(`^/(?:var/www/[^/]+|srv/[^/]+|home/[^/]+|app)/`)
	moduleVersion = regexp.MustCompile(`@v?[0-9]+(?:\.[0-9]+)*(?:[-+][^/]*)?(?:/|$)`)
	hexBundle     = regexp.MustCompile(`^[0-9a-fA-F]*[0-9][0-9a-fA-F]*$`)
	namedBundle   = regexp.MustCompile(`^[A-Za-z0-9_]{8}$`)
	capitalBundle = regexp.MustCompile(`^[A-Z2-7]{8}$`)
	dashedBundle  = regexp.MustCompile(`^[A-Za-z0-9_-]{8}$`)
	capitalWord   = regexp.MustCompile(`^[A-Z][a-z]+$`)
	// nameWord is a part of a name a person would write: settings, AppShell, s3Upload, v2, 3D.
	nameWord = regexp.MustCompile(`^[0-9]*(?:i18n|l10n|a11y|e2e|k8s|[A-Z]|[A-Z]?[a-z]+)?[0-9]*(?:(?:[A-Z][a-z]+|[A-Z]{2,})[0-9]*)*$`)
	// builtDir is a folder in which a build tool names every file.
	builtDir      = regexp.MustCompile(`(?:^|/)(?:_app/immutable|_nuxt)/`)
	scriptFile    = regexp.MustCompile(`(?i)\.(?:[mc]?[jt]s|[jt]sx|vue|svelte)$`)
	shortName     = regexp.MustCompile(`[A-Za-z0-9_$]+`)
	queryText     = regexp.MustCompile(`\s*\((?:Connection: [^()]*, )?SQL: .*`)
	duplicateText = regexp.MustCompile(`Duplicate entry '.*' for key`)
	urlPath       = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://[^\s"'/]+)/[^\s"']*`)
	filePath      = regexp.MustCompile(`(^|[\s"'(=\[])/[^\s"'()\[\],:]+`)
	longWord      = regexp.MustCompile(`[A-Za-z0-9]{20,}`)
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
		components = append(components, exceptionComponents(event.Platform, exception)...)
	}
	if len(components) > 0 {
		return components
	}
	if event.Message != "" {
		return []string{groupMessage(firstString(event.messageTemplate, event.Message))}
	}
	return []string{"watchet:fallback:" + firstString(event.Culprit, "unknown")}
}

func exceptionComponents(platform string, exception Exception) []string {
	components := []string{firstString(exception.Type, "Error")}
	if len(exception.Frames) == 0 {
		return append(components, groupMessage(exception.Value))
	}
	inApp := hasAppFrame(platform, exception.Frames)
	// Frames of the framework alone are the same for many errors, so the message has to tell them apart.
	unplaced := platform == "php" && !inApp
	count := 0
	for i := len(exception.Frames) - 1; i >= 0 && count < 5; i-- {
		f := exception.Frames[i]
		if inApp && !f.InApp {
			continue
		}
		component, unnamed := frameComponent(platform, f)
		components = append(components, component)
		unplaced = unplaced || unnamed
		count++
	}
	if unplaced {
		components = append(components, placeMessage(platform, exception.Value))
	}
	return components
}

// hasAppFrame reports whether the stack names a place in the app. The PHP frame without a function is the script that
// started the request or command, such as public/index.php: it says something only when it failed itself.
func hasAppFrame(platform string, frames []Frame) bool {
	for _, f := range frames {
		if f.InApp && (platform != "php" || f.Function != "") {
			return true
		}
	}
	return frames[len(frames)-1].InApp
}

// frameComponent also reports whether the frame lost its file or function name to a constant.
func frameComponent(platform string, f Frame) (string, bool) {
	module := inlinePage
	if f.Module != "" || !pageAddress(firstString(f.Filename, f.AbsPath)) {
		module = frameModule(firstString(f.Module, f.Filename, f.AbsPath))
	}
	unnamed := module == inlinePage || strings.Contains(module, onlyHash)
	function := frameFunction(f.Function)
	if platform == "javascript" {
		stable := maskShortNames(function)
		unnamed = unnamed || stable != function
		function = stable
	}
	return module + ":" + function, unnamed
}

// pageAddress reports a frame of an inline script: browsers name the page's own address as its file.
func pageAddress(file string) bool {
	u, err := url.Parse(file)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && !scriptFile.MatchString(u.Path)
}

// maskShortNames replaces the names a minifier picks, which change with every build.
func maskShortNames(s string) string {
	return shortName.ReplaceAllStringFunc(s, func(name string) string {
		if len(name) > 2 || isDigit(name[0]) {
			return name
		}
		return "<v>"
	})
}

// placeMessage is the message of an error whose frames do not name its place. Such messages often carry a query, a
// path or a random key, and each of those would open an issue of its own.
func placeMessage(platform, s string) string {
	s = queryText.ReplaceAllString(firstLine(s), "")
	s = duplicateText.ReplaceAllString(s, "Duplicate entry for key")
	s = urlPath.ReplaceAllString(s, "${1}/<path>")
	s = filePath.ReplaceAllString(s, "${1}<path>")
	s = longWord.ReplaceAllStringFunc(s, func(word string) string {
		if len(numberText.FindAllString(word, 2)) < 2 {
			return word
		}
		return "<token>"
	})
	s = groupMessage(s)
	if platform == "javascript" {
		return maskShortNames(s)
	}
	return s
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
	if ext == "" {
		return s
	}
	stem := strings.TrimSuffix(filename, ext)
	switch second := path.Ext(stem); second {
	case ".chunk", ".min", ".bundle":
		stem, ext = strings.TrimSuffix(stem, second), second+ext
	}
	if sep := strings.LastIndexAny(stem, ".-"); sep > 0 && bundleHash(stem[sep+1:]) {
		return dir + stem[:sep] + ext
	}
	// Eight characters of a hash can hold a dash themselves.
	if sep := len(stem) - 9; sep > 0 && strings.IndexByte(".-", stem[sep]) >= 0 && dashedHash(stem[sep+1:]) {
		return dir + stem[:sep] + ext
	}
	if scriptFile.MatchString(ext) && wholeHash(dir, stem) {
		return dir + onlyHash + ext
	}
	return s
}

func bundleHash(s string) bool {
	if len(s) >= 6 && hexBundle.MatchString(s) || capitalBundle.MatchString(s) {
		return true
	}
	return namedBundle.MatchString(s) && !capitalWord.MatchString(s) &&
		(strings.ContainsFunc(s, unicode.IsDigit) || bothCases(s))
}

func dashedHash(s string) bool {
	return dashedBundle.MatchString(s) && bothCases(s) && !ordinaryName(s)
}

// wholeHash reports a name that is nothing but a hash. Without a readable part before it, an ordinary name of the same
// length is told apart by its words, except where a build tool names every file.
func wholeHash(dir, stem string) bool {
	if builtDir.MatchString(dir) && bundleHash(stem) {
		return true
	}
	return dashedHash(stem) || len(stem) >= 6 && hexBundle.MatchString(stem) && !ordinaryName(stem)
}

func bothCases(s string) bool {
	return strings.ContainsFunc(s, unicode.IsUpper) && strings.ContainsFunc(s, unicode.IsLower)
}

func ordinaryName(s string) bool {
	for part := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == '-' || r == '_' }) {
		if !nameWord.MatchString(part) {
			return false
		}
	}
	return true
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
