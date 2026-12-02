package archtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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

func TestS1_WIRE_1_TestSourceIsLinkedOnlyUnderItsBuildTag(t *testing.T) {
	t.Parallel()
	guard, err := os.ReadFile(filepath.Join(root, "cmd/hub/alerttest.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(guard), "//go:build alerttest\n") {
		t.Fatal("cmd/hub/alerttest.go lacks the alerttest build constraint")
	}
	const imported = "internal/hub/alerting/alerttest\""
	err = filepath.WalkDir(filepath.Join(root, "cmd"), func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return err
		}
		source, err := os.ReadFile(file)
		if err == nil && strings.Contains(string(source), imported) && filepath.Base(file) != "alerttest.go" {
			t.Errorf("%s imports the test source without the build tag", file)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
