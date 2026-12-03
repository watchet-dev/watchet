package archtest

import (
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAgentFixturesRequireBuildTags(t *testing.T) {
	for _, check := range []struct {
		dir, file string
		tags      []string
		included  bool
	}{
		{"cmd/hub", "agenttest.go", nil, false},
		{"cmd/hub", "agenttest.go", []string{"agents"}, false},
		{"cmd/hub", "agenttest.go", []string{"agenttest"}, false},
		{"cmd/hub", "agenttest.go", []string{"agents", "agenttest"}, true},
		{"internal/hub/gateway", "agenttest.go", nil, false},
		{"internal/hub/gateway", "agenttest.go", []string{"agents"}, false},
		{"internal/hub/gateway", "agenttest.go", []string{"agenttest"}, false},
		{"internal/hub/gateway", "agenttest.go", []string{"agents", "agenttest"}, true},
		{"cmd/agent", "features_agenttest.go", nil, false},
		{"cmd/agent", "features_agenttest.go", []string{"agenttest"}, true},
	} {
		ctx := build.Default
		ctx.BuildTags = check.tags
		included, err := ctx.MatchFile(filepath.Join(root, check.dir), check.file)
		if err != nil || included != check.included {
			t.Errorf("%s/%s with tags %v: included %t, want %t (%v)", check.dir, check.file, check.tags, included, check.included, err)
		}
	}
}

func TestS1_DB_9_AgentStoreOwnership(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/quota/store.go":   {Data: []byte("package quota; const leaked = \"UPDATE servers SET token_gen = 9\"; const commands = \"SELECT id FROM agent_commands\"")},
		"internal/hub/servers/store.go": {Data: []byte("package servers; const allowed = \"UPDATE servers SET token_gen = 9\"")},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S1-DB-9"]) != 2 {
		t.Fatalf("findings: %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S1-DB-9"] {
		t.Error(finding)
	}
}

func TestS1_WIRE_3_WebsocketLayer(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/app/illegal.go":               {Data: []byte(`package app; import "github.com/coder/websocket"`)},
		"internal/hub/gateway/legal.go":             {Data: []byte(`package gateway; import "github.com/coder/websocket"`)},
		"internal/agent/conn/legal.go":              {Data: []byte(`package conn; import "github.com/coder/websocket"`)},
		"internal/hub/gateway/gatewaytest/legal.go": {Data: []byte(`package gatewaytest; import "github.com/coder/websocket"`)},
		"internal/hub/gateway/extra/illegal.go":     {Data: []byte(`package extra; import "github.com/coder/websocket/wsjson"`)},
		"internal/agent/conn/extra/illegal.go":      {Data: []byte(`package extra; import "github.com/coder/websocket"`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S1-WIRE-3"]) != 3 {
		t.Fatalf("findings: %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S1-WIRE-3"] {
		t.Error(finding)
	}
}

func TestS1_WIRE_3_ReleaseBinariesExcludeGatewayTest(t *testing.T) {
	for _, tags := range []string{"", "agents"} {
		cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-tags", tags, "./cmd/hub", "./cmd/agent")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go list (tags %q): %v\n%s", tags, err, out)
		}
		for line := range strings.Lines(string(out)) {
			if strings.HasSuffix(strings.TrimSpace(line), "/internal/hub/gateway/gatewaytest") {
				t.Errorf("release dependency with tags %q: %s", tags, line)
			}
		}
	}
}

func TestS1_WIRE_5_AgentLinkLayers(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/proto/bad.go":        {Data: []byte(`package proto; import "github.com/watchet-dev/watchet/internal/hub/db"`)},
		"internal/agent/conn/bad.go":   {Data: []byte(`package conn; import "github.com/watchet-dev/watchet/internal/hub/servers"`)},
		"internal/hub/servers/bad.go":  {Data: []byte(`package servers; import "github.com/watchet-dev/watchet/internal/hub/gateway"`)},
		"internal/hub/gateway/bad.go":  {Data: []byte(`package gateway; import "github.com/watchet-dev/watchet/internal/hub/alerting"`)},
		"internal/hub/gateway/good.go": {Data: []byte(`package gateway; import "github.com/watchet-dev/watchet/internal/hub/servers"`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S1-WIRE-5"]) != 4 {
		t.Fatalf("findings: %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S1-WIRE-5"] {
		t.Error(finding)
	}
}
