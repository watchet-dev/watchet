package archtest

import (
	"os"
	"testing"
	"testing/fstest"
)

func TestS2_WIRE_2_S2_DB_4_SitesBoundaries(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/app/bad.go":            {Data: []byte("package app; import \"github.com/watchet-dev/watchet/internal/hub/sites/probe\"; const query = \"SELECT * FROM site_checks\"")},
		"internal/hub/sites/probe/bad.go":    {Data: []byte(`package probe; import "github.com/watchet-dev/watchet/internal/hub/db"`)},
		"internal/hub/sites/schedule/bad.go": {Data: []byte(`package schedule; import "github.com/watchet-dev/watchet/internal/hub/egress"`)},
		"internal/hub/sites/bad.go":          {Data: []byte(`package sites; import "github.com/watchet-dev/watchet/internal/hub/sites/api"`)},
		"internal/hub/sites/probe/good.go":   {Data: []byte(`package probe; import "github.com/watchet-dev/watchet/internal/hub/egress"`)},
		"internal/hub/sites/store.go":        {Data: []byte(`package sites; const query = "SELECT * FROM site_checks"`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S2-WIRE-2"]) != 4 || len(findings["S2-DB-4"]) != 1 {
		t.Fatalf("findings: %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"S2-WIRE-2", "S2-DB-4"} {
		for _, finding := range findings[rule] {
			t.Error(finding)
		}
	}
}
