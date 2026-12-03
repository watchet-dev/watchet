package archtest

import (
	"os"
	"testing"
	"testing/fstest"
)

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
		"internal/hub/app/illegal.go":   {Data: []byte(`package app; import "github.com/coder/websocket"`)},
		"internal/hub/gateway/legal.go": {Data: []byte(`package gateway; import "github.com/coder/websocket"`)},
		"internal/agent/conn/legal.go":  {Data: []byte(`package conn; import "github.com/coder/websocket"`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S1-WIRE-3"]) != 1 {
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
