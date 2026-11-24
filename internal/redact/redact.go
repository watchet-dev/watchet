// Package redact removes secrets from text and structured logs.
package redact

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
)

var tokenPattern = regexp.MustCompile(`wt[a-z]_[A-Za-z0-9_-]{43}`)

var secrets struct {
	sync.RWMutex
	values []string
}

// Secret registers literal strings of at least eight bytes for redaction.
func Secret(values ...string) {
	secrets.Lock()
	defer secrets.Unlock()
	for _, value := range values {
		if len(value) >= 8 && !slices.Contains(secrets.values, value) {
			secrets.values = append(secrets.values, value)
		}
	}
	slices.SortFunc(secrets.values, func(a, b string) int { return len(b) - len(a) })
}

// String masks bearer tokens and registered secrets anywhere in the text.
func String(s string) string {
	s = tokenPattern.ReplaceAllStringFunc(s, func(token string) string {
		return token[:4] + "***"
	})
	secrets.RLock()
	defer secrets.RUnlock()
	for _, value := range secrets.values {
		s = strings.ReplaceAll(s, value, "***")
	}
	return s
}

// URL formats a URL with user information and fragments removed and its query masked.
func URL(u *url.URL) string {
	if u == nil {
		return ""
	}
	safe := *u
	safe.User = nil
	safe.Fragment = ""
	safe.RawFragment = ""
	safe.ForceQuery = false
	safe.RawQuery = ""
	result := String(safe.String())
	if u.RawQuery != "" {
		result += "?***"
	}
	return result
}

// Allowed marks an explicitly permitted log value.
type Allowed struct{ V string }

// Allow passes a value through the redacting log handler.
func Allow(v string) Allowed { return Allowed{V: v} }
