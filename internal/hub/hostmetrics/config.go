package hostmetrics

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

type metricsConfig struct {
	SampleInterval int             `json:"sample_interval_s"`
	SendInterval   int             `json:"send_interval_s"`
	DiskInterval   int             `json:"disk_interval_s"`
	Docker         bool            `json:"docker"`
	Mounts         json.RawMessage `json:"mounts_exclude"`
	NICs           json.RawMessage `json:"nic_exclude"`
}

func (row serverConfig) agentConfig() metricsConfig {
	return metricsConfig{
		row.sampleInterval, row.sendInterval, row.diskInterval, row.dockerEnabled,
		json.RawMessage(row.mountsExclude), json.RawMessage(row.nicExclude),
	}
}

func metricsFieldSet() servers.FieldSet {
	writable := []string{
		"docker_enabled", "docker_alert_removed", "docker_history", "sample_interval_s", "send_interval_s",
		"disk_interval_s", "mounts_exclude", "nic_exclude",
	}
	return servers.FieldSet{
		Name: "metrics", Columns: append([]string{"status", "status_since_ms", "last_sample_ms"}, writable...),
		Writable: writable, Validate: validateField, Derived: derivedMetricsFields,
	}
}

// derivedMetricsFields also gives the stored columns their API types: SQLite hands back the flags as
// integers and the pattern lists as JSON text, which would otherwise reach clients as 0/1 and a string.
func derivedMetricsFields(row map[string]any) map[string]any {
	send, _ := row["send_interval_s"].(int64)
	sample, _ := row["sample_interval_s"].(int64)
	out := map[string]any{"offline_after_s": offlineAfter(int(send), int(sample))}
	for _, column := range []string{"docker_enabled", "docker_alert_removed", "docker_history"} {
		if flag, ok := row[column].(int64); ok {
			out[column] = flag != 0
		}
	}
	for _, column := range []string{"mounts_exclude", "nic_exclude"} {
		if text, ok := row[column].(string); ok && json.Valid([]byte(text)) {
			out[column] = json.RawMessage(text)
		}
	}
	return out
}

var nicPattern = regexp.MustCompile(`^[A-Za-z0-9_.:*?-]+$`)

func validateField(column string, raw json.RawMessage) (any, error) {
	switch column {
	case "docker_enabled", "docker_alert_removed", "docker_history":
		var value *bool
		if json.Unmarshal(raw, &value) == nil && value != nil {
			return *value, nil
		}
	case "sample_interval_s":
		return validateInterval(column, raw, 5, 60)
	case "send_interval_s":
		return validateInterval(column, raw, 10, 300)
	case "disk_interval_s":
		return validateInterval(column, raw, 10, 3600)
	case "mounts_exclude":
		return validatePatterns(column, raw, 128, 2700, func(value string) bool { return strings.HasPrefix(value, "/") })
	case "nic_exclude":
		return validatePatterns(column, raw, 32, 700, nicPattern.MatchString)
	}
	return nil, invalidField(column, "Expected a boolean")
}

func validateInterval(column string, raw json.RawMessage, low, high int) (any, error) {
	var value int
	if json.Unmarshal(raw, &value) != nil || value < low || value > high {
		return nil, invalidField(column, "Interval is out of range")
	}
	return value, nil
}

func validatePatterns(column string, raw json.RawMessage, patternLimit, columnLimit int, allowed func(string) bool) (any, error) {
	var values []string
	if json.Unmarshal(raw, &values) != nil || values == nil || len(values) > 20 {
		return nil, invalidField(column, "Expected up to 20 patterns")
	}
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if len(value) == 0 || len(value) > patternLimit || !allowed(value) || seen[value] {
			return nil, invalidField(column, "Invalid or duplicate pattern")
		}
		if _, err := path.Match(value, ""); err != nil {
			return nil, invalidField(column, "Invalid pattern")
		}
		seen[value] = true
	}
	encoded, err := json.Marshal(values)
	if err != nil || len(encoded) > columnLimit {
		return nil, invalidField(column, "Encoded patterns are too long")
	}
	return string(encoded), nil
}

func invalidField(column, message string) error {
	return &httpx.Error{
		Status: 400, Code: "validation", Message: "Invalid server fields",
		Fields: httpx.FieldErrors{column: {Code: "invalid", Message: message}},
	}
}
