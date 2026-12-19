package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/agent/release"
	"github.com/watchet-dev/watchet/internal/installer"
)

func TestS8_BLD_1_S13_REL_1_Assets(t *testing.T) {
	dir := t.TempDir()
	sums := map[string]string{}
	for _, arch := range []string{"amd64", "arm64", "armv7"} {
		name := "watchet-agent-" + arch
		if err := os.WriteFile(filepath.Join(dir, name), []byte("agent "+arch), 0o755); err != nil {
			t.Fatal(err)
		}
		sums[name] = fmt.Sprintf("%x", sha256.Sum256([]byte("agent "+arch)))
	}
	if err := assets("1.2.3", dir); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(dir, "install-agent.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"base='" + release.Repository + "'", "version='1.2.3'", sums["watchet-agent-amd64"], sums["watchet-agent-arm64"], sums["watchet-agent-armv7"]} {
		if !strings.Contains(string(script), text) {
			t.Errorf("install-agent.sh lacks %q", text)
		}
	}
	hub, err := os.ReadFile(filepath.Join(dir, "install-hub.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hub), "image='"+installer.HubImage+"'\nversion='1.2.3'\n") {
		t.Error("install-hub.sh does not install the release's image")
	}
	got, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%x  install-agent.sh\n%x  install-hub.sh\n%s  watchet-agent-amd64\n%s  watchet-agent-arm64\n%s  watchet-agent-armv7\n",
		sha256.Sum256(script), sha256.Sum256(hub), sums["watchet-agent-amd64"], sums["watchet-agent-arm64"], sums["watchet-agent-armv7"])
	if string(got) != want {
		t.Fatalf("SHA256SUMS =\n%s\nwant\n%s", got, want)
	}
	if err := os.Remove(filepath.Join(dir, "watchet-agent-armv7")); err != nil {
		t.Fatal(err)
	}
	if err := assets("1.2.4", dir); err == nil {
		t.Fatal("a missing agent gave release files")
	}
}

func TestS8_REL_5_Notes(t *testing.T) {
	changelog := []byte("# Changelog\n\n## Unreleased\n- Next.\n\n## v0.2.0\n\n- Add sites.\n- Fix a crash.\n\n" +
		"## v0.1.0-alpha\n- Alpha.\n\n## v0.1.0\n\n## v0.0.9\n- Old.\n")
	got, err := notes(changelog, "0.2.0")
	if err != nil || got != "- Add sites.\n- Fix a crash.\n" {
		t.Fatalf("notes = %q, %v", got, err)
	}
	for _, version := range []string{"0.1.0", "0.3.0", "0.1"} {
		if got, err := notes(changelog, version); err == nil {
			t.Errorf("notes(%q) = %q, want an error", version, got)
		}
	}
}
