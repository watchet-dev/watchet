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

const filtered = "[Filtered]"

var (
	sensitiveKey = regexp.MustCompile(`(?i)password|passwd|secret|token|api[_-]?key|auth|cookie|session|csrf|xsrf|credit|card|cvv|ssn|private[_-]?key`)
	bearerValue  = regexp.MustCompile(`(?i)\bBearer +[^\s,;]+`)
	urlValue     = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s<>"']+`)
	cardRun      = regexp.MustCompile(`[0-9]+(?:[ -][0-9]+)*`)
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
		scrubValues(e)
	}
}

func scrubValues(e *Event) {
	maskFields(shortString, &e.Logger, &e.Transaction, &e.Release, &e.Environment, &e.ServerName, &e.Dist)
	maskFields(8<<10, &e.Message, &e.messageTemplate)
	for i := range e.Exceptions {
		ex := &e.Exceptions[i]
		maskFields(shortString, &ex.Type, &ex.Module)
		maskFields(1024, &ex.Value)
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
		maskFields(shortString, &u.ID, &u.Username, &u.Email)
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
			maskFields(shortString, &tag[1])
		}
	}
	for i := range e.Fingerprint {
		maskFields(shortString, &e.Fingerprint[i])
	}
	mapStrings(e.Contexts, func(s string) string { return maskedString(s, shortString) }, false)
	if e.SDK != nil {
		maskFields(shortString, &e.SDK.Name, &e.SDK.Version)
	}
	scrubJSON(e.Extra, e.sensitiveExtraKeys, 4<<10, shortString)
	for i := range e.Breadcrumbs {
		b := &e.Breadcrumbs[i]
		maskFields(shortString, &b.Type, &b.Category, &b.Level)
		maskFields(500, &b.Message)
		scrubJSON(b.Data, b.sensitiveDataKeys, 1024, 500)
	}
}

func scrubJSON(obj map[string]any, sensitiveKeys map[string]bool, size, stringSize int) {
	for key := range sensitiveKeys {
		if _, exists := obj[key]; exists {
			obj[key] = filtered
		}
	}
	mapStrings(obj, func(s string) string { return maskedString(s, stringSize) }, true)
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

func maskValue(s string) string {
	s = bearerValue.ReplaceAllString(s, "Bearer "+filtered)
	s = urlValue.ReplaceAllStringFunc(s, stripURL)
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
