package archtest

import (
	"os"
	"testing"
	"testing/fstest"
)

func TestS4_DB_4_ErrorTableOwnership(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/sites/store.go": {Data: []byte(`package sites
const p = "UPDATE error_projects SET paused=1"
const q = "DELETE FROM error_issues"
const r = "INSERT INTO error_events VALUES (1)"
const s = "DELETE FROM error_event_ids"
const c = "INSERT INTO error_counts_1h VALUES (1)"
const h = "REPLACE INTO error_user_hashes VALUES (1)"
const a = "DELETE FROM error_project_counts_1h"
const l = "UPDATE workspaces SET limit_error_projects=2"
`)},
		"internal/hub/errtrack/store.go": {Data: []byte(`package errtrack; const s = "UPDATE error_projects SET paused=1"`)},
		"internal/hub/quota/store.go":    {Data: []byte(`package quota; const s = "UPDATE workspaces SET limit_error_projects=2"`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S4-DB-4"]) != 8 {
		t.Fatalf("ownership findings = %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S4-DB-4"] {
		t.Error(finding)
	}
}

func TestS4_WIRE_2_ErrorDependencies(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/errtrack/views.go": {Data: []byte(`package errtrack
import (
	"github.com/watchet-dev/watchet/internal/hub/errtrack/api"
	"github.com/watchet-dev/watchet/internal/hub/sites"
	"github.com/watchet-dev/watchet/internal/hub/hostmetrics"
	"github.com/watchet-dev/watchet/internal/hub/access"
)
`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S4-WIRE-2"]) != 3 {
		t.Fatalf("dependency findings = %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S4-WIRE-2"] {
		t.Error(finding)
	}
}
