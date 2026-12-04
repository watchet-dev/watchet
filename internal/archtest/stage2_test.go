package archtest

import (
	"bytes"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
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

func TestS2_ARCH_1_WorkspaceOutboundCalls(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/sites/probe/bad.go":       {Data: []byte(`package probe; import "net/http"; var a = &http.Client{}; var b = http.DefaultClient`)},
		"internal/hub/netcheck/bad.go":          {Data: []byte(`package netcheck; import n "net"; var a = &n.Dialer{}`)},
		"internal/hub/notify/bad.go":            {Data: []byte(`package notify; import "crypto/tls"; var a = tls.Dial`)},
		"internal/hub/alerting/bad.go":          {Data: []byte(`package alerting; import "net/http"; var a = &http.Transport{}`)},
		"internal/hub/egress/good.go":           {Data: []byte(`package egress; import "net/http"; var a = &http.Client{}`)},
		"internal/hub/sites/probe/good_test.go": {Data: []byte(`package probe; import "net/http"; var a = &http.Client{}`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S2-ARCH-1"]) != 5 {
		t.Fatalf("findings: %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S2-ARCH-1"] {
		t.Error(finding)
	}
}

func TestS2_EGR_4_ReleaseExcludesTestHooks(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "watchet")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/hub")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("release build: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), "go", "tool", "nm", binary).CombinedOutput()
	if err != nil {
		t.Fatalf("inspect release symbols: %v\n%s", err, out)
	}
	for _, banned := range []string{"egress.SetTestHooks", "main.egressTestModule"} {
		if bytes.Contains(out, []byte(banned)) {
			t.Errorf("untagged build includes %s", banned)
		}
	}
	for _, path := range []string{"internal/hub/egress/testhook_egresstest.go", "cmd/hub/egresstest.go"} {
		dir, file := filepath.Split(path)
		name := filepath.Join(root, dir)
		cfg := build.Default
		match, err := cfg.MatchFile(name, file)
		if err != nil || match {
			t.Errorf("untagged %s matched: %v", path, err)
		}
		cfg.BuildTags = []string{"egresstest"}
		match, err = cfg.MatchFile(name, file)
		if err != nil || !match {
			t.Errorf("tagged %s did not match: %v", path, err)
		}
	}
}
