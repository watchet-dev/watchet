package access

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/test/migrated"
)

// TestS0_DB_22_WorkspaceAuditUsesItsIndex: the page of a quiet workspace must not read the log of the whole hub.
func TestS0_DB_22_WorkspaceAuditUsesItsIndex(t *testing.T) {
	t.Parallel()
	d := migrated.Open(t, db.Options{Path: filepath.Join(t.TempDir(), "watchet.db"), Clock: clock.NewFake(time.Unix(100, 0))})
	id := "one"
	for _, f := range []AuditFilter{{WorkspaceID: &id, Limit: 50}, {WorkspaceSlug: "one", Limit: 50}} {
		query, args := auditQuery(f)
		rows, err := d.Reader().QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var plan []string
		for rows.Next() {
			var node, parent, unused int
			var detail string
			if err := rows.Scan(&node, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if all := strings.Join(plan, "; "); !strings.Contains(all, "audit_log_workspace (workspace_id=?") || strings.Contains(all, "SCAN a") {
			t.Errorf("plan of the audit of a workspace: %s", all)
		}
	}
}
