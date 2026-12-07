//go:build !agenttest

package main

import (
	"go/build"
	"testing"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/module"
)

func TestS1_AGT_13_ReleaseExcludesTestBuild(t *testing.T) {
	cfg := build.Default
	cfg.BuildTags = nil
	if match, err := cfg.MatchFile(".", "features_agenttest.go"); err != nil || match {
		t.Fatal(match, err)
	}
	cfg.BuildTags = []string{"agenttest"}
	if match, err := cfg.MatchFile(".", "features_agenttest.go"); err != nil || !match {
		t.Fatal(match, err)
	}
	client := &conn.Client{Modules: &module.Registry{}}
	if err := registerFeatures(client, &agentcmd.Registry{}); err != nil {
		t.Fatal(err)
	}
	if len(client.Modules.Names()) != 0 {
		t.Fatal("release advertises test modules")
	}
}

func TestS5_WIRE_3_BackupFixtureEnvironmentIsAgenttestOnly(t *testing.T) {
	t.Setenv("WATCHET_AGENT_RESTIC", "/fixture/restic")
	t.Setenv("WATCHET_AGENT_ETC", "/fixture/etc")
	t.Setenv("WATCHET_AGENT_CACHE", "/fixture/cache")
	o := backupOptions()
	if o.Restic != backup.DefaultRestic || o.Etc != backup.DefaultEtcDir || o.Cache != backup.DefaultCacheDir || setupTestMode() {
		t.Fatal("release agent accepted backup fixture environment")
	}
}
