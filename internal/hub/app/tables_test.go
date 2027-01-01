package app_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// table names the package a table belongs to, and why the purge of a workspace leaves its rows, if it does.
type table struct{ owner, stays string }

const (
	hubWide = "holds nothing of a workspace"
	dumps   = "archived dumps stay until an operator purges the repository (S5-REPO-3)"
)

// tables lists every table of the schema (S1-MNT-8). A new one goes here with its package; when it holds something of a
// workspace, that package registers a purge hook or the table hangs on another one by cascade.
var tables = map[string]table{
	"agent_commands":           {"gateway", ""},
	"alert_rule_channels":      {"alerting/api", ""},
	"api_tokens":               {"auth", ""},
	"alert_rules":              {"alerting", ""},
	"audit_log":                {"access", "ages out by the retention of the audit log"},
	"backup_hub_bucket":        {"backups", hubWide},
	"backup_jobs":              {"backups", ""},
	"backup_read_tokens":       {"backups", "go 30 days after they expired (S5-TOK-4), their repository stays"},
	"backup_repos":             {"backups", dumps},
	"backup_runs":              {"backups", ""},
	"backup_snapshots":         {"backups", dumps},
	"backup_sources":           {"backups", ""},
	"backup_ssh_keys":          {"backups", ""},
	"backup_targets":           {"backups", dumps},
	"backup_windows":           {"backups", dumps},
	"container_metrics_1h":     {"hostmetrics", ""},
	"container_metrics_1m":     {"hostmetrics", ""},
	"counters":                 {"settings/counters", hubWide},
	"disk_metrics_1h":          {"hostmetrics", ""},
	"disk_metrics_1m":          {"hostmetrics", ""},
	"domain_lookups":           {"sites", "shared by the sites of the hub, goes once no site asks for it"},
	"email_sends":              {"notify/email", "goes a day after the email, before any purge"},
	"error_counts_1h":          {"errtrack", ""},
	"error_event_ids":          {"errtrack", ""},
	"error_events":             {"errtrack", ""},
	"error_issue_releases":     {"errtrack", ""},
	"error_issues":             {"errtrack", ""},
	"error_project_counts_1h":  {"errtrack", ""},
	"error_projects":           {"errtrack", ""},
	"error_releases":           {"errtrack", ""},
	"error_user_hashes":        {"errtrack", ""},
	"fan_metrics_1h":           {"hostmetrics", ""},
	"fan_metrics_1m":           {"hostmetrics", ""},
	"goose_db_version":         {"db", hubWide},
	"heartbeat_pings":          {"heartbeats", ""},
	"heartbeat_status_log":     {"heartbeats", ""},
	"heartbeats":               {"heartbeats", ""},
	"incident_messages":        {"status", ""},
	"incidents":                {"alerting", ""},
	"invites":                  {"workspaces", ""},
	"item_groups":              {"groups", ""},
	"maintenance_run_items":    {"windows", ""},
	"maintenance_runs":         {"windows", ""},
	"maintenance_state":        {"maintenance", hubWide},
	"maintenance_window_items": {"windows", ""},
	"maintenance_windows":      {"windows", ""},
	"metrics_1h":               {"hostmetrics", ""},
	"metrics_1m":               {"hostmetrics", ""},
	"metrics_raw":              {"hostmetrics", ""},
	"metrics_state":            {"hostmetrics", hubWide},
	"notification_channels":    {"notify/api", ""},
	"notifications_log":        {"notify", ""},
	"report_schedule_channels": {"reports", ""},
	"report_schedule_sites":    {"reports", ""},
	"report_schedules":         {"reports", ""},
	"report_sendings":          {"reports", ""},
	"rollup_dirty":             {"hostmetrics", ""},
	"server_containers":        {"hostmetrics", ""},
	"servers":                  {"servers", ""},
	"sessions":                 {"auth", hubWide},
	"settings":                 {"settings", hubWide},
	"site_checks":              {"sites", ""},
	"site_checks_1h":           {"sites", ""},
	"site_state":               {"sites", ""},
	"site_status_log":          {"sites", ""},
	"sites":                    {"sites", ""},
	"ssl_target_sites":         {"sites", ""},
	"ssl_targets":              {"sites", ""},
	"status_page_items":        {"status", ""},
	"status_pages":             {"status", ""},
	"telegram_links":           {"notify/hubbot", ""},
	"telegram_presses":         {"notify/hubbot", hubWide},
	"temp_metrics_1h":          {"hostmetrics", ""},
	"temp_metrics_1m":          {"hostmetrics", ""},
	"totp_recovery_codes":      {"auth", hubWide},
	"users":                    {"users", hubWide},
	"workspace_members":        {"workspaces", ""},
	"workspaces":               {"workspaces", "keeps the address, which no other workspace gets"},
}

// byName are the references the schema does not declare: the column names the table.
var byName = map[string]string{"server_id": "servers", "project_id": "error_projects"}

const goneWorkspace = "gone"

// filler puts one row of a workspace in a table, after the rows it refers to.
type filler struct {
	t    *testing.T
	h    *apptest.Hub
	keys map[string]map[string]any // the row of each table filled so far
}

func (f filler) fill(name string) map[string]any {
	f.t.Helper()
	if row, done := f.keys[name]; done {
		return row
	}
	parents := map[string][2]string{}
	for _, key := range f.h.Read(f.t, "SELECT \"table\", \"from\", \"to\" FROM pragma_foreign_key_list(?)", name) {
		parents[key["from"].(string)] = [2]string{key["table"].(string), key["to"].(string)}
	}
	row := map[string]any{}
	f.keys[name] = row
	for _, column := range f.h.Read(f.t, "SELECT name, type, \"notnull\" AS required, dflt_value IS NOT NULL AS preset, pk FROM pragma_table_info(?)", name) {
		field := column["name"].(string)
		parent, declared := parents[field]
		if named := byName[field]; named != "" && !declared {
			parent, declared = [2]string{named, "id"}, true
		}
		switch {
		case field == "workspace_id" || parent[0] == "workspaces":
			row[field] = goneWorkspace
		case column["required"] == int64(0) && column["pk"] == int64(0) || column["preset"] == int64(1):
		case declared:
			row[field] = f.fill(parent[0])[parent[1]]
		case column["type"] == "TEXT":
			row[field] = name
		case column["type"] == "BLOB":
			row[field] = fmt.Appendf(nil, "%-32.32s", name)
		// A row of now: the retention of its table must not take it before the purge.
		case field == "ts":
			row[field] = f.h.Clock().Now().Truncate(time.Hour).Unix()
		case field == "created" || field == "updated" || strings.HasSuffix(field, "_ms"):
			row[field] = f.h.Clock().Now().UnixMilli()
		default:
			row[field] = int64(3600)
		}
	}
	fields := slices.Sorted(maps.Keys(row))
	values := make([]any, len(fields))
	for i, field := range fields {
		values[i] = row[field]
	}
	f.h.Exec(f.t, "INSERT INTO "+name+" (\""+strings.Join(fields, "\",\"")+"\") VALUES (?"+strings.Repeat(",?", len(fields)-1)+")", values...)
	return row
}

func TestS1_MNT_8_EveryTableHasAnOwnerAndAPurge(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	count := func() map[string]int64 {
		counts := map[string]int64{}
		for _, row := range h.Read(t, "SELECT name FROM sqlite_schema WHERE type='table' AND name NOT GLOB 'sqlite_*'") {
			name := row["name"].(string)
			counts[name] = rows(t, h, name)
		}
		return counts
	}
	before := count()
	for name := range before {
		owned, listed := tables[name]
		if !listed {
			t.Errorf("table %s has no owner: add it to the list of this test", name)
		} else if !names(t, owned.owner, name) {
			t.Errorf("package %s, the owner of %s, does not name it", owned.owner, name)
		}
	}
	for name := range tables {
		if _, exists := before[name]; !exists {
			t.Errorf("table %s is gone from the schema: drop it from the list", name)
		}
	}
	if t.Failed() {
		return
	}

	h.Exec(t, "INSERT INTO workspaces (id,name,slug,created,updated) VALUES (?,?,?,0,0)", goneWorkspace, "Gone", goneWorkspace)
	// The rows only have to exist, so that nobody has to teach this test the rules of a new column.
	h.Exec(t, "PRAGMA ignore_check_constraints=ON")
	f := filler{t: t, h: h, keys: map[string]map[string]any{}}
	for _, name := range slices.Sorted(maps.Keys(tables)) {
		if tables[name].stays == "" {
			f.fill(name)
		}
	}
	// The purge takes the size of the events off the project's total.
	h.Exec(t, "UPDATE error_projects SET stored_bytes=3600 WHERE workspace_id=?", goneWorkspace)
	h.Exec(t, "PRAGMA ignore_check_constraints=OFF")
	for name, n := range count() {
		if tables[name].stays == "" && n == before[name] {
			t.Errorf("no row of the workspace in %s", name)
		}
	}
	h.Exec(t, "UPDATE workspaces SET status='deleted', purge_at=1 WHERE id=?", goneWorkspace)
	// The made up rows may stop a step before the purge; what counts is that the purge ran to its end.
	if err := h.RunJob("maintenance_hourly"); err != nil {
		t.Log(err)
	}
	if rows(t, h, "workspaces WHERE id=? AND purged_ms IS NOT NULL", goneWorkspace) != 1 {
		t.Fatalf("the workspace was not purged:\n%s", h.Logs())
	}
	after := count()
	for _, name := range slices.Sorted(maps.Keys(tables)) {
		if tables[name].stays == "" && after[name] > before[name] {
			t.Errorf("the purge of a workspace leaves its rows in %s, a table of %s", name, tables[name].owner)
		}
	}
}

// names reports whether the code of a hub package, tests aside, names a table.
func names(t *testing.T, owner, name string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", filepath.FromSlash(owner), "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	word := regexp.MustCompile(`\b` + name + `\b`)
	return slices.ContainsFunc(files, func(file string) bool {
		if strings.HasSuffix(file, "_test.go") {
			return false
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return word.Match(source)
	})
}
