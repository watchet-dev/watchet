package metrics

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
)

// Config is the persisted and wire representation of the metrics section.
type Config struct {
	SampleInterval int      `json:"sample_interval_s"`
	SendInterval   int      `json:"send_interval_s"`
	DiskInterval   int      `json:"disk_interval_s"`
	Docker         bool     `json:"docker"`
	Mounts         []string `json:"mounts_exclude"`
	NICs           []string `json:"nic_exclude"`
}

func DefaultConfig() Config {
	return Config{
		SampleInterval: 10, SendInterval: 30, DiskInterval: 60,
		Mounts: []string{"/boot", "/boot/*", "/snap/*"},
		NICs:   []string{"lo", "veth*", "docker*", "br-*"},
	}
}

func parseConfig(raw []byte) (Config, error) {
	var c Config
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return Config{}, fmt.Errorf("invalid metrics configuration")
	}
	for _, name := range []string{"sample_interval_s", "send_interval_s", "disk_interval_s", "docker", "mounts_exclude", "nic_exclude"} {
		if v := fields[name]; len(v) == 0 || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return Config{}, fmt.Errorf("invalid metrics field %s", name)
		}
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return Config{}, fmt.Errorf("invalid metrics configuration")
	}
	switch {
	case c.SampleInterval < 5 || c.SampleInterval > 60:
		return Config{}, fmt.Errorf("invalid metrics field sample_interval_s")
	case c.SendInterval < 10 || c.SendInterval > 300:
		return Config{}, fmt.Errorf("invalid metrics field send_interval_s")
	case c.DiskInterval < 10 || c.DiskInterval > 3600:
		return Config{}, fmt.Errorf("invalid metrics field disk_interval_s")
	case !validPatterns(c.Mounts, 128, 2700, mountPattern):
		return Config{}, fmt.Errorf("invalid metrics field mounts_exclude")
	case !validPatterns(c.NICs, 32, 700, nicPattern):
		return Config{}, fmt.Errorf("invalid metrics field nic_exclude")
	}
	return c, nil
}

func validPatterns(patterns []string, maxBytes, columnBytes int, allowed func(string) bool) bool {
	if len(patterns) > 20 {
		return false
	}
	seen := make(map[string]bool, len(patterns))
	for _, pattern := range patterns {
		if len(pattern) == 0 || len(pattern) > maxBytes || seen[pattern] || !allowed(pattern) {
			return false
		}
		if _, err := path.Match(pattern, ""); err != nil {
			return false
		}
		seen[pattern] = true
	}
	encoded, err := json.Marshal(patterns)
	return err == nil && len(encoded) <= columnBytes
}

func mountPattern(pattern string) bool { return pattern[0] == '/' }

func nicPattern(pattern string) bool {
	for _, ch := range pattern {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
		case ch == '_', ch == '.', ch == ':', ch == '*', ch == '?', ch == '-':
		default:
			return false
		}
	}
	return true
}

func (c Config) effective() Config {
	c.SendInterval = max(c.SendInterval, c.SampleInterval)
	c.DiskInterval = max(c.DiskInterval, c.SampleInterval)
	return c
}
