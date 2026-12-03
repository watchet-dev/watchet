//go:build agenttest

package main

import (
	"testing"

	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/module"
)

func TestS1_AGT_13_TestBuild(t *testing.T) {
	client := &conn.Client{Modules: &module.Registry{}}
	if err := registerFeatures(client, &agentcmd.Registry{}); err != nil {
		t.Fatal(err)
	}
	if names := client.Modules.Names(); len(names) != 1 || names[0] != "test" {
		t.Fatal(names)
	}
}
