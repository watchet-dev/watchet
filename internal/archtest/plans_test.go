package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

// growingTables grow with time or with traffic, so a statement that reads one whole gets slower for the life of a hub.
var growingTables = []string{
	"agent_commands", "audit_log", "backup_runs", "backup_snapshots", "container_metrics_1h", "container_metrics_1m",
	"disk_metrics_1h", "disk_metrics_1m", "email_sends", "error_counts_1h", "error_event_ids", "error_events", "error_issues",
	"error_user_hashes", "fan_metrics_1h", "fan_metrics_1m", "heartbeat_pings", "heartbeat_status_log",
	"incidents", "maintenance_run_items", "maintenance_runs", "metrics_1h", "metrics_1m", "metrics_raw", "notifications_log",
	"report_sendings", "site_checks", "site_checks_1h", "site_status_log", "temp_metrics_1h", "temp_metrics_1m",
}

// allowedScans are the statements that may read a growing table whole, by file and table, with the reason.
var allowedScans = map[string]string{
	"internal/hub/alerting/store_outages.go incidents":            "one workspace's incidents for a page or a report, bounded by their retention",
	"internal/hub/access/store.go audit_log":                      "the log of the whole hub, newest first; one workspace has its index",
	"internal/hub/backups/store_housekeeping.go backup_snapshots": "hourly; a row per backup file that still exists",
	"internal/hub/maintenance/store.go notifications_log":         "hourly prune, in chunks",
	"internal/hub/windows/store.go maintenance_runs":              "hourly prune and the purge of a workspace; a few rows per window",
}

var (
	sqlStatement = regexp.MustCompile(`(?i)^\s*(select|update|delete|insert|with)\b`)
	sqlTable     = regexp.MustCompile(`(?i)\b(?:from|join|update|into)\s+(\w+)(?:\s+(?:as\s+)?(\w+))?`)
	planScan     = regexp.MustCompile(`^SCAN (\w+)(?: USING (?:COVERING )?INDEX (\w+))?`)
	planWide     = regexp.MustCompile(`^SEARCH (\w+) USING .*\(workspace_id=\?\)$`)
)

// scannedTables are the growing tables a statement reads whole, or a workspace's whole part of.
func scannedTables(query string, plan []string, partial map[string]bool) []string {
	names := make(map[string]string)
	for _, m := range sqlTable.FindAllStringSubmatch(query, -1) {
		names[m[1]] = m[1]
		if m[2] != "" {
			names[m[2]] = m[1]
		}
	}
	var found []string
	for _, step := range plan {
		m := planScan.FindStringSubmatch(step)
		if m == nil {
			m = planWide.FindStringSubmatch(step)
		} else if partial[m[2]] {
			continue // a partial index holds only the rows in question, such as the unsent messages
		}
		if m != nil && slices.Contains(growingTables, names[m[1]]) {
			found = append(found, names[m[1]])
		}
	}
	return found
}

// TestS0_DB_22_NoScanOfAGrowingTable asks SQLite for the plan of every statement written as one literal. Statements put
// together at run time are not seen.
func TestS0_DB_22_NoScanOfAGrowingTable(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: clock.Real()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	column := func(query string, args ...any) ([]string, error) {
		rows, err := d.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		columns, err := rows.Columns()
		if err != nil {
			return nil, err
		}
		var values []string
		for rows.Next() {
			var value string
			into := make([]any, len(columns))
			for i := range into {
				into[i] = new(any)
			}
			into[len(into)-1] = &value
			if err := rows.Scan(into...); err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, rows.Err()
	}
	indexes, err := column(`SELECT name FROM sqlite_master WHERE type = 'index' AND sql LIKE '% WHERE %'`)
	if err != nil {
		t.Fatal(err)
	}
	partial := make(map[string]bool, len(indexes))
	for _, name := range indexes {
		// These two hold the whole history but its open rows.
		partial[name] = name != "incidents_resolved" && name != "agent_commands_finished"
	}

	explained, used := 0, make(map[string]bool)
	check := func(file string, line int, query string) {
		plan, err := column("EXPLAIN QUERY PLAN "+query, make([]any, strings.Count(query, "?"))...)
		if err != nil {
			return // a part of a statement
		}
		explained++
		for _, table := range scannedTables(query, plan, partial) {
			key := file + " " + table
			if allowedScans[key] == "" {
				t.Errorf("%s:%d reads all of %s, a table that keeps growing: %s", file, line, table, strings.Join(plan, "; "))
			}
			used[key] = true
		}
	}
	tree := os.DirFS(root)
	err = fs.WalkDir(tree, "internal/hub", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") || within(file, "internal/hub/apptest") {
			return err
		}
		body, err := fs.ReadFile(tree, file)
		if err != nil {
			return err
		}
		files := token.NewFileSet()
		source, err := parser.ParseFile(files, file, body, 0)
		if err != nil {
			return err
		}
		ast.Inspect(source, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			if query, err := strconv.Unquote(literal.Value); err == nil && sqlStatement.MatchString(query) {
				check(file, files.Position(literal.Pos()).Line, query)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if explained < 400 {
		t.Fatalf("only %d statements were explained: the test no longer finds them", explained)
	}
	for key := range allowedScans {
		if !used[key] {
			t.Errorf("%s needs no exception any more", key)
		}
	}
}
