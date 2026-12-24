package api

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"

	"github.com/watchet-dev/watchet/internal/version"
)

var fixedLimiters = []string{
	"login_email_ip", "login_ip", "login_net", "login_email", "confirm_session", "confirm_user", "hash_ip", "hash_user", "code_user", "join_view", "join_accept", "join_net", "invite_create", "download",
	"sites.check_now", "sites.test", "ssl.check_now", "sites.write", "ssl.write",
	"errors_project", "errors_global", "errors.test_event",
	"backups.run_now", "backups.maintain", "backups.read_token",
	"heartbeats.ping_ip", "heartbeats.ping_token",
}

func (a *Routes) metrics(w http.ResponseWriter, _ *http.Request) error {
	var report strings.Builder
	sample := func(metric string, value any) { fmt.Fprintf(&report, "watchet_%s %v\n", metric, value) }
	labeled := func(metric, key, label string, value any) {
		fmt.Fprintf(&report, "watchet_%s{%s=%q} %v\n", metric, key, label, value)
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	stats := a.DB.Stats()
	fmt.Fprintf(&report, "watchet_build_info{version=%q,commit=%q} 1\n", version.Version, version.Commit)
	sample("uptime_seconds", a.Clock.Now().Sub(a.Options.Started).Seconds())
	sample("process_resident_memory_bytes", residentBytes())
	sample("go_heap_bytes", mem.HeapAlloc)
	sample("go_goroutines", runtime.NumGoroutine())
	labeled("db_write_queue", "priority", "normal", stats.QueueNormal)
	labeled("db_write_queue", "priority", "low", stats.QueueLow)
	sample("db_commits_total", stats.Commits)
	sample("db_rollbacks_total", stats.Rollbacks)
	sample("db_busy_total", stats.Busy)
	sample("db_write_seconds_sum", stats.DurationSum.Seconds())
	sample("db_write_seconds_count", stats.DurationCount)
	sample("db_write_seconds_max", stats.DurationMax.Seconds())
	for i, count := range a.Router.Responses() {
		labeled("http_responses_total", "class", []string{"2xx", "3xx", "4xx", "5xx"}[i], count)
	}
	for i, count := range a.Options.Logins() {
		labeled("auth_logins_total", "result", []string{"ok", "fail", "throttled"}[i], count)
	}
	rejected := a.Options.Rejected()
	for _, limiter := range fixedLimiters {
		labeled("ratelimit_rejected_total", "limiter", limiter, rejected[limiter])
	}
	for _, job := range a.Jobs.Status() {
		switch job.Name {
		case "health_probe", "disk_check", "sessions_gc", "heartbeat", "selfbackup":
			var last int64
			if !job.LastSuccess.IsZero() {
				last = job.LastSuccess.Unix()
			}
			labeled("job_last_success_timestamp_seconds", "job", job.Name, last)
			labeled("job_failures_total", "job", job.Name, job.Failures)
		}
	}
	sample("disk_free_bytes", stats.DiskFreeBytes)
	diskLow := 0
	if stats.DiskLow {
		diskLow = 1
	}
	sample("disk_low", diskLow)
	for _, write := range a.Extra {
		write(&report)
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, err := w.Write([]byte(report.String()))
	return err
}
