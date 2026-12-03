// Package redact removes secrets from text and structured logs.
package redact

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// JSON masks secrets in the decoded strings and keys of raw. Numbers stay exact and
// no HTML escaping is added, so a clean payload keeps its size.
func JSON(raw json.RawMessage) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return nil, errors.New("invalid JSON for redaction")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(redactValue(value)); err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSuffix(out.Bytes(), []byte("\n"))), nil
}

func redactValue(value any) any {
	switch v := value.(type) {
	case string:
		return String(v)
	case []any:
		for i := range v {
			v[i] = redactValue(v[i])
		}
		return v
	case map[string]any:
		clean := make(map[string]any, len(v))
		for key, item := range v {
			clean[String(key)] = redactValue(item)
		}
		return clean
	default:
		return v
	}
}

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
			// Audit metadata passes through String after JSON encoding.
			if jsonValue, err := json.Marshal(value); err == nil {
				escaped := string(jsonValue[1 : len(jsonValue)-1])
				if !slices.Contains(secrets.values, escaped) {
					secrets.values = append(secrets.values, escaped)
				}
			}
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
