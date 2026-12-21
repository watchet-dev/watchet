// Package email sends Watchet notifications through the hub's SMTP settings, within daily limits per workspace
// and per hub, and serves those settings (Stage 15).
package email

import (
	"bytes"
	"encoding/json"
	"net/mail"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

// maxRecipients is how many addresses one channel may send to (S15-MAIL-1).
const maxRecipients = 10

// Config is an email channel's config.
type Config struct {
	To []string `json:"to"`
}

// Address checks one bare email address of at most 254 characters.
func Address(s string) bool {
	if len(s) > 254 || strings.ContainsAny(s, "<>\r\n") {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s
}

// Parse decodes and checks a config (S15-MAIL-1).
func Parse(raw json.RawMessage) (Config, error) {
	var c Config
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return Config{}, notify.Invalid("config", "email: expected an object with to")
	}
	switch {
	case len(c.To) == 0:
		return Config{}, &notify.ConfigError{Field: "to", Code: "required", Message: "to: at least one address"}
	case len(c.To) > maxRecipients:
		return Config{}, &notify.ConfigError{Field: "to", Code: "too_many", Message: "to: at most 10 addresses"}
	}
	seen := make(map[string]bool, len(c.To))
	for i, address := range c.To {
		address = strings.TrimSpace(address)
		if !Address(address) {
			return Config{}, notify.Invalid("to", "to: invalid address "+address)
		}
		if seen[strings.ToLower(address)] {
			return Config{}, &notify.ConfigError{Field: "to", Code: "duplicate", Message: "to: " + address + " is listed twice"}
		}
		seen[strings.ToLower(address)] = true
		c.To[i] = address
	}
	return c, nil
}

// Normalize checks a config and returns it as stored.
func Normalize(raw json.RawMessage) (json.RawMessage, error) {
	c, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(c)
}

// View is the config as an API answer shows it (S15-CH-2): each address masked for an observer.
func View(stored json.RawMessage, observer bool) map[string]any {
	c, err := Parse(stored)
	if err != nil {
		return map[string]any{}
	}
	to := make([]string, len(c.To))
	for i, address := range c.To {
		to[i] = address
		if observer {
			to[i] = secrets.Mask(address)
		}
	}
	return map[string]any{"to": to}
}
