package archtest

import (
	"os"
	"testing"
	"testing/fstest"
)

func TestS1_WIRE_2_S1_DB_4_Stage1Boundaries(t *testing.T) {
	t.Parallel()
	fixtures := fstest.MapFS{
		"internal/hub/alerting/bad.go":    {Data: []byte(`package alerting; import ("net/http"; "github.com/watchet-dev/watchet/internal/hub/notify")`)},
		"internal/hub/quota/store.go":     {Data: []byte("package quota; const statement = \"DELETE FROM notifications_log\"")},
		"internal/hub/dashboard/store.go": {Data: []byte("package dashboard; const statement = \"SELECT id FROM incidents\"")},
	}
	findings, err := inspectSources(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings["S1-WIRE-2"]) != 2 || len(findings["S1-DB-4"]) != 2 {
		t.Fatalf("violations not reported: %v", findings)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"S1-WIRE-2", "S1-DB-4"} {
		for _, finding := range findings[rule] {
			t.Error(finding)
		}
	}
}
