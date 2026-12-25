package errtrack

import (
	"crypto/hmac"
	"crypto/sha256"
	"maps"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	filtered = "[Filtered]"

	sensitiveName = `password|passwd|secret|token|api[_-]?key|auth|cookie|session|csrf|xsrf|credit|card|cvv|ssn|private[_-]?key`
)

var (
	sensitiveKey = regexp.MustCompile(`(?i)` + sensitiveName + `|^(?:(?:http|url)\.(?:query|fragment)|query_string)$`)
	bearerValue  = regexp.MustCompile(`(?i)\bBearer +[^\s,;]+`)
	// Slashes may be escaped, as PHP writes them in JSON.
	urlValue = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*:(?:\\?/){2}[^\s<>"']+`)
	cardRun  = regexp.MustCompile(`[0-9]+(?:[ -][0-9]+)*`)
	// pathQuery is an address without a host: browsers record the pages of their own site so.
	pathQuery  = regexp.MustCompile(`(^|[\s"'(\[=,])(\\?/[^\s<>"'()?#]*)[?#][^\s<>"')\]]*`)
	emailValue = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}`)
	// scaledImage is the name of a picture for dense screens, logo@2x.png, which reads as an address.
	scaledImage = regexp.MustCompile(`@[0-9]+x\.[a-z]+$`)
	// equalsPair and quotedPair are a sensitive key with its value inside a text: password=x, "password": "x". The end
	// of a list or an object cannot be found with a pattern, so it hides the rest of the text.
	equalsPair = regexp.MustCompile(`(?i)([a-z0-9_.-]*(?:` + sensitiveName + `)[a-z0-9_.-]*=)` +
		`(?:\[Filtered\]|"[^"]*(?:"|$)|'[^']*(?:'|$)|[^\s&;,"'<>)]+)`)
	quotedPair = regexp.MustCompile(`(?i)(\\?["'][a-z0-9_.-]*(?:` + sensitiveName + `)[a-z0-9_.-]*\\?["']\s*(?::|=>)\s*)` +
		`(?:\[Filtered\]|[\[{](?s:.*)|\\"[^"]*(?:"|$)|"(?:[^"\\]|\\.)*(?:"|$)|'(?:[^'\\]|\\.)*(?:'|$)|[^\s,}\]]+)`)
	// sqlStatement ends at its first value. Laravel puts the values in without quotes, so what follows one of them
	// cannot be told from it.
	sqlStatement = regexp.MustCompile(`(?s)(\bSQL: .*?\b(?i:VALUES|SET|WHERE|HAVING)\b).*`)
	// rowValues are the values that MySQL and PostgreSQL quote from the row they refuse.
	rowValues = regexp.MustCompile(`(?m)(Duplicate entry '|Key \(.*?\)=\(|Failing row contains \().*?` +
		`(' for key|\) (?:already exists|is not present|is still referenced|conflicts)|$)`)
)

func eventIP(raw string, client netip.Addr) netip.Addr {
	if raw == "{{auto}}" {
		return client.Unmap()
	}
	ip, err := netip.ParseAddr(raw)
	if err != nil || ip.Zone() != "" {
		return netip.Addr{}
	}
	return ip.Unmap()
}

func eventUserHash(user *EventUser, client netip.Addr, key []byte) *[16]byte {
	if user == nil {
		return nil
	}
	kind, value := "id", user.ID
	if value == "" {
		kind, value = "email", user.Email
	}
	if value == "" {
		ip := eventIP(user.IP, client)
		if !ip.IsValid() {
			return nil
		}
		kind, value = "ip_address", ip.String()
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(kind + ":" + value))
	hash := [16]byte(mac.Sum(nil))
	return &hash
}

func scrub(e *Event, p projectRow, client netip.Addr) {
	if !p.keepExtra {
		e.Extra = nil
	}
	if user := e.User; user != nil {
		if !p.keepEmail {
			user.Email = ""
		}
		ip := eventIP(user.IP, client)
		user.IP = ""
		if ip.IsValid() {
			switch p.ipMode {
			case "full":
				user.IP = ip.String()
			case "truncate":
				bits := 48
				if ip.Is4() {
					bits = 24
				}
				user.IP = netip.PrefixFrom(ip, bits).Masked().Addr().String()
			}
		}
	}
	if r := e.Request; r != nil {
		r.URL = stripURL(r.URL)
		if ref, ok := r.Headers["Referer"]; ok {
			r.Headers["Referer"] = stripURL(ref)
		}
	}
	if p.scrubEnabled {
		scrubValues(e, p.keepEmail)
	}
}

func scrubValues(e *Event, keepEmail bool) {
	text := func(limit int) func(string) string {
		return func(s string) string { return cutBytes(maskText(s, keepEmail), limit) }
	}
	maskTexts := func(limit int, fields ...*string) {
		for _, field := range fields {
			*field = text(limit)(*field)
		}
	}
	maskFields(shortString, &e.Logger, &e.Release, &e.Environment, &e.ServerName, &e.Dist)
	maskTexts(shortString, &e.Transaction)
	maskTexts(8<<10, &e.Message, &e.messageTemplate)
	for i := range e.Exceptions {
		ex := &e.Exceptions[i]
		maskFields(shortString, &ex.Type, &ex.Module)
		maskTexts(1024, &ex.Value)
		if ex.Mechanism != nil {
			maskFields(shortString, &ex.Mechanism.Type)
		}
		for j := range ex.Frames {
			f := &ex.Frames[j]
			maskFields(500, &f.Filename, &f.AbsPath)
			maskFields(shortString, &f.Module, &f.Function, &f.ContextLine)
			for k := range f.PreContext {
				maskFields(shortString, &f.PreContext[k])
			}
			for k := range f.PostContext {
				maskFields(shortString, &f.PostContext[k])
			}
		}
	}
	if u := e.User; u != nil {
		maskTexts(shortString, &u.ID, &u.Username, &u.Email)
	}
	if r := e.Request; r != nil {
		maskFields(2000, &r.URL)
		maskFields(shortString, &r.Method)
		for key, value := range r.Headers {
			r.Headers[key] = maskedString(value, shortString)
		}
	}
	// Classifications saved before truncation also apply during a privacy recheck.
	for _, i := range e.sensitiveTags {
		e.Tags[i][1] = filtered
	}
	for i := range e.Tags {
		tag := &e.Tags[i]
		if sensitiveKey.MatchString(tag[0]) {
			tag[1] = filtered
		} else {
			maskTexts(shortString, &tag[1])
		}
	}
	for i := range e.Fingerprint {
		maskTexts(shortString, &e.Fingerprint[i])
	}
	mapStrings(e.Contexts, text(shortString), false)
	if e.SDK != nil {
		maskFields(shortString, &e.SDK.Name, &e.SDK.Version)
	}
	scrubJSON(e.Extra, e.sensitiveExtraKeys, 4<<10, text(shortString))
	for i := range e.Breadcrumbs {
		b := &e.Breadcrumbs[i]
		maskFields(shortString, &b.Type, &b.Category, &b.Level)
		maskTexts(500, &b.Message)
		scrubJSON(b.Data, b.sensitiveDataKeys, 1024, text(500))
	}
}

func scrubJSON(obj map[string]any, sensitiveKeys map[string]bool, size int, mask func(string) string) {
	for key := range sensitiveKeys {
		if _, exists := obj[key]; exists {
			obj[key] = filtered
		}
	}
	mapStrings(obj, mask, true)
	limitObject(obj, size)
}

func maskFields(limit int, fields ...*string) {
	for _, field := range fields {
		*field = maskedString(*field, limit)
	}
}

func maskedString(s string, limit int) string {
	return cutBytes(maskValue(s), limit)
}

// maskText is maskValue for what a running program wrote. In a line of code the same rules would hide the code itself.
func maskText(s string, keepEmail bool) string {
	s = maskValue(s)
	s = pathQuery.ReplaceAllString(s, "${1}${2}")
	s = sqlStatement.ReplaceAllString(s, "${1} "+filtered)
	s = rowValues.ReplaceAllString(s, "${1}"+filtered+"${2}")
	s = quotedPair.ReplaceAllString(s, "${1}"+filtered)
	s = equalsPair.ReplaceAllString(s, "${1}"+filtered)
	if !keepEmail {
		s = emailValue.ReplaceAllStringFunc(s, func(address string) string {
			if scaledImage.MatchString(address) {
				return address
			}
			return "<email>"
		})
	}
	return s
}

func maskValue(s string) string {
	s = bearerValue.ReplaceAllString(s, "Bearer "+filtered)
	s = urlValue.ReplaceAllStringFunc(s, func(address string) string {
		return stripURL(strings.ReplaceAll(address, `\/`, "/"))
	})
	var out strings.Builder
	consumed := 0
	for _, match := range cardRun.FindAllStringIndex(s, -1) {
		start, end := match[0], match[1]
		out.WriteString(s[consumed:start])
		run := s[start:end]
		// A preceding address can share a space with a card number. Keep
		// its last numeric group out of the Luhn scan.
		if start > 0 && (s[start-1] == '.' || s[start-1] == ':') {
			groupEnd := start
			for groupEnd < end && isDigit(s[groupEnd]) {
				groupEnd++
			}
			prefixEnd := strings.LastIndexAny(s[max(0, start-46):start], " \t\r\n[(")
			prefixStart := max(0, start-46) + prefixEnd + 1
			if ip, err := netip.ParseAddr(s[prefixStart:groupEnd]); err == nil && ip.IsValid() {
				out.WriteString(s[start:groupEnd])
				run = s[groupEnd:end]
			}
		}
		out.WriteString(maskCardRun(run))
		consumed = end
	}
	if consumed == 0 {
		return s
	}
	out.WriteString(s[consumed:])
	return out.String()
}

func stripURL(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	u.User = nil
	u.RawQuery, u.Fragment, u.RawFragment = "", "", ""
	u.ForceQuery = false
	return u.String()
}

func maskCardRun(run string) string {
	if len(run) < 13 {
		return run
	}
	var out strings.Builder
	copied := 0
	for start := 0; start < len(run); {
		end := cardEnd(run, start)
		if end > start {
			out.WriteString(run[copied:start])
			out.WriteString(filtered)
			copied, start = end, end
		}
		for start < len(run) && isDigit(run[start]) {
			start++
		}
		for start < len(run) && !isDigit(run[start]) {
			start++
		}
	}
	if copied == 0 {
		return run
	}
	out.WriteString(run[copied:])
	return out.String()
}

func cardEnd(s string, start int) int {
	var digits [19]byte
	n, end := 0, 0
	for i := start; i < len(s) && n < len(digits); i++ {
		if !isDigit(s[i]) {
			continue
		}
		digits[n] = s[i] - '0'
		n++
		if n >= 13 && (i+1 == len(s) || !isDigit(s[i+1])) && luhn(digits[:n]) {
			end = i + 1
		}
	}
	return end
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func luhn(digits []byte) bool {
	sum := 0
	for i, d := range digits {
		v := int(d)
		if (len(digits)-i)%2 == 0 {
			v *= 2
			if v > 9 {
				v -= 9
			}
		}
		sum += v
	}
	return sum%10 == 0
}

// limitObject drops the last keys of an object until its encoding fits, encoding only the entries it drops.
func limitObject(obj map[string]any, limit int) {
	keys := slices.Sorted(maps.Keys(obj))
	for size := objectSize(obj); len(keys) > 0 && size > limit; keys = keys[:len(keys)-1] {
		last := keys[len(keys)-1]
		size -= objectSize(map[string]any{last: obj[last]}) - len("{}") + len(",")
		delete(obj, last)
	}
}
