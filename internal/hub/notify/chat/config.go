// Package chat sends Watchet notifications to the incoming webhooks of Slack (and Mattermost, which takes the same
// format), Discord and Google Chat (Stage 16).
package chat

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/url"
	"regexp"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

// The channel types of this package.
const (
	Slack      = "slack"
	Discord    = "discord"
	GoogleChat = "googlechat"
)

// Config is a channel's config: the incoming webhook's URL, a secret as a whole (S16-CH-2).
type Config struct {
	URL string `json:"url"`
}

var (
	// discordHosts are the hosts Discord's clients copy webhook URLs with (S16-DC-1).
	discordHosts = []string{"discord.com", "discordapp.com", "ptb.discord.com", "canary.discord.com"}
	// discordPath is a webhook's path, with an optional API version.
	discordPath = regexp.MustCompile(`^/api(?:/v[0-9]{1,2})?/webhooks/[0-9]{1,25}/[A-Za-z0-9_-]{1,100}$`)
	// discordThread is the thread_id a webhook may post into.
	discordThread = regexp.MustCompile(`^[0-9]{1,25}$`)
	// googleChatPath is the path of a space's incoming webhook.
	googleChatPath = regexp.MustCompile(`^/v1/spaces/[A-Za-z0-9_-]{1,100}/messages$`)
)

// Parse decodes and checks a stored config of the given type.
func Parse(kind string, raw json.RawMessage) (Config, error) {
	var c Config
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return Config{}, notify.Invalid("config", kind+": expected an object with url")
	}
	if err := notify.CheckURL("url", c.URL, true); err != nil {
		return Config{}, err
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		return Config{}, notify.Invalid("url", "url: expected an absolute http or https URL")
	}
	switch kind {
	case Discord:
		if !official(u, discordHosts) || !discordPath.MatchString(u.EscapedPath()) || !discordQuery(u.Query()) {
			return Config{}, &notify.ConfigError{
				Field: "url", Code: "discord_url", Message: "url: expected a Discord webhook URL (https://discord.com/api/webhooks/…)",
			}
		}
	case GoogleChat:
		q := u.Query()
		if !official(u, []string{"chat.googleapis.com"}) || !googleChatPath.MatchString(u.EscapedPath()) ||
			q.Get("key") == "" || q.Get("token") == "" {
			return Config{}, &notify.ConfigError{
				Field: "url", Code: "googlechat_url",
				Message: "url: expected a Google Chat webhook URL (https://chat.googleapis.com/v1/spaces/…)",
			}
		}
	}
	return c, nil
}

// official reports whether a URL is https on one of hosts, without a port.
func official(u *url.URL, hosts []string) bool {
	host := strings.ToLower(u.Host)
	for _, h := range hosts {
		if u.Scheme == "https" && host == h {
			return true
		}
	}
	return false
}

// discordQuery allows only the thread a webhook posts into.
func discordQuery(q url.Values) bool {
	for key, values := range q {
		if key != "thread_id" || len(values) != 1 || !discordThread.MatchString(values[0]) {
			return false
		}
	}
	return true
}

// Normalize checks a client's config and returns it as stored.
func Normalize(kind string, raw json.RawMessage) (json.RawMessage, error) {
	c, err := Parse(kind, raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(c)
}

// Merge applies a PATCH to the stored config (S16-CH-1): a PATCH without url keeps the stored one.
func Merge(kind string, stored json.RawMessage, changes map[string]json.RawMessage) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(stored, &fields); err != nil {
		return nil, err
	}
	maps.Copy(fields, changes)
	merged, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return Normalize(kind, merged)
}

// View is the config as an API answer shows it (S16-CH-2): the URL's host only, masked for an observer.
func View(stored json.RawMessage, observer bool) map[string]any {
	var c Config
	if json.Unmarshal(stored, &c) != nil {
		return map[string]any{}
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" {
		return map[string]any{}
	}
	host := u.Host
	if observer {
		host = secrets.Mask(host)
	}
	return map[string]any{"host": host}
}
