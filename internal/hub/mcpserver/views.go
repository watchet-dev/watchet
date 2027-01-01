package mcpserver

import (
	"encoding/json"
	"strings"
	"time"
)

// object is an answer of a route.
type object map[string]any

// views name the fields of the API's types that tools pass on (S27-SEC-1); every other field stays in the hub. The keys
// are the headings of docs/api-reference.md, where a test looks the fields up; a second word names a field of the type that is
// an object or a list of them.
var views = map[string][]string{
	"sites.SiteItem": {
		"id", "name", "type", "url", "host", "port", "tags", "status", "status_since_ms", "paused", "muted_until_ms", "last_check_ms",
		"last_latency_ms", "last_status_code", "last_error", "uptime_24h",
	},
	"sites.SiteView": {
		"id", "name", "type", "url", "host", "port", "tags", "status", "status_since_ms", "paused", "muted_until_ms", "last_check_ms",
		"last_latency_ms", "last_status_code", "last_error", "uptime_24h", "method", "interval_s", "timeout_ms", "expected_status",
		"keyword", "keyword_mode", "conditions", "follow_redirects", "fail_threshold", "latency_threshold_ms", "check_ssl", "check_domain",
		"dns_type", "dns_mode", "dns_records", "dns_server",
	},
	"sites.TargetView": {
		"id", "host", "port", "enabled", "issuer", "not_after_ms", "chain_valid", "hostname_ok", "error", "domain", "domain_expires_ms",
		"domain_error", "muted_until_ms", "last_checked_ms", "warn_days", "check_domain",
	},
	"sites.CheckResult": {"ts_ms", "ok", "status_code", "latency_ms", "error"},
	"servers.Server": {
		"id", "name", "tags", "connected", "last_seen_ms", "muted_until_ms", "agent_version", "update_available",
	},
	"hostmetrics.LiveResult servers":      {"status", "cpu", "mem_pct", "disk_max_pct", "load1", "cores", "containers"},
	"hostmetrics.LatestResult":            {"status", "disks_partial"},
	"hostmetrics.LatestResult sample":     {"ts_ms", "cpu", "load", "mem", "swap", "net", "diskio", "uptime_s"},
	"hostmetrics.LatestResult disks":      {"mount", "used", "total", "avail", "pct", "inodes_pct"},
	"hostmetrics.LatestResult temps":      {"name", "kind", "c"},
	"hostmetrics.LatestResult fans":       {"name", "rpm"},
	"hostmetrics.LatestResult docker":     {"state", "error", "truncated"},
	"hostmetrics.LatestResult containers": {"name", "image", "state", "down_since_ms", "cpu", "mem_used", "mem_limit"},
	"Incident": {
		"id", "source_type", "source_id", "source_name", "kind", "severity", "state", "cause", "last_reason", "value", "started_ms",
		"resolved_ms", "last_seen_ms", "event_count", "acked", "acked_by",
	},
	"errtrack.Issue": {
		"id", "project_id", "title", "culprit", "level", "platform", "status", "first_seen_ms", "last_seen_ms", "event_count",
		"user_count", "environments", "first_release", "last_release", "resolved_ms", "resolved_in_release", "ignored_until_ms",
		"regressed_ms",
	},
	// The user, the request, the breadcrumbs, the contexts and the extra data of an event tell who the visitor was.
	"errtrack.EventDetail": {"id", "ts_ms", "level", "platform", "transaction", "release", "environment", "message", "tags"},
	"errtrack.Exception":   {"type", "value"},
	"errtrack.Frame":       {"filename", "module", "function", "lineno", "in_app", "context_line"},
	"errtrack.ProjectDetail": {
		"id", "name",
	},
	"backups.JobView": {
		"id", "server_id", "server_name", "label", "enabled", "schedule", "time_zone", "next_run_ms", "last_status", "last_run_ms",
		"last_success_ms", "last_size_bytes", "missed_since_ms", "snapshot_count",
	},
	"backups.SourceDetails": {"name", "type", "database", "present"},
	"heartbeats.View": {
		"id", "name", "schedule_kind", "period_s", "cron", "time_zone", "grace_s", "status", "status_since_ms", "paused",
		"muted_until_ms", "last_ping_ms", "last_ping_kind", "last_duration_ms", "next_due_ms",
	},
	"status.Page": {
		"id", "code", "slug", "title", "intro", "lang", "time_zone", "enabled", "indexed", "hide_incidents", "items",
	},
	"windows.Window": {"id", "name", "duration_min", "all", "items", "next_start_ms"},
	"windows.Run":    {"id", "name", "all", "items", "start_ms", "end_ms"},
}

// view keeps the fields of a type that hold something. Points in time go out as RFC 3339, without the "_ms" of their name.
func view(kind string, from any) object {
	source, _ := from.(map[string]any)
	if source == nil {
		source, _ = from.(object)
	}
	out := object{}
	for _, name := range views[kind] {
		value := source[name]
		switch v := value.(type) {
		case nil:
			continue
		case string:
			if v == "" {
				continue
			}
		case []any:
			if len(v) == 0 {
				continue
			}
		case json.Number:
			if at, ok := moment(name, v); ok {
				out[strings.TrimSuffix(name, "_ms")] = at
				continue
			}
		}
		out[name] = value
	}
	return out
}

// moment reads a field in milliseconds as a point in time, unless its name says that it is a length of time.
func moment(name string, value json.Number) (string, bool) {
	ms, err := value.Int64()
	if err != nil || !strings.HasSuffix(name, "_ms") {
		return "", false
	}
	for _, length := range []string{"latency", "duration", "timeout"} {
		if strings.Contains(name, length) {
			return "", false
		}
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339), true
}

// list applies a view to every item of a list.
func list(kind string, items any) []object {
	raw, _ := items.([]any)
	out := make([]object, len(raw))
	for i, item := range raw {
		out[i] = view(kind, item)
	}
	return out
}

// page is a list with the cursor of the next page, when there is one.
func page(kind string, answer object) object {
	out := object{"items": list(kind, answer["items"])}
	if next, ok := answer["next_cursor"].(string); ok && next != "" {
		out["next_cursor"] = next
	}
	return out
}

// text returns a string field, "" without it.
func (o object) text(name string) string {
	s, _ := o[name].(string)
	return s
}
