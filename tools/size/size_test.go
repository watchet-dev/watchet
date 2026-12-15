//go:build size

package size

import (
	"bytes"
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestS0_2_S0_CI_4_ArtifactSizes(t *testing.T) {
	const root = "../.."
	hub, err := os.Stat(root + "/dist/watchet")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("hub: %d bytes", hub.Size())
	if hub.Size() > 45_000_000 {
		t.Errorf("hub exceeds 45 MB")
	}
	for _, artifact := range []string{"watchet", "watchet-linux-amd64", "watchet-linux-arm64", "watchet-darwin-arm64"} {
		binary, err := os.ReadFile(filepath.Join(root, "dist", artifact))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(binary, []byte("POST /servers/{id}/test-commands")) {
			t.Errorf("%s includes the hub agent fixture", artifact)
		}
	}
	for _, arch := range []string{"amd64", "arm64", "armv7"} {
		checkAgent(t, filepath.Join(root, "dist/release", "watchet-agent-"+arch))
	}
}

func checkAgent(t *testing.T, name string) {
	t.Helper()
	binary, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d bytes", filepath.Base(name), len(binary))
	if len(binary) > 15_000_000 {
		t.Errorf("%s exceeds 15 MB", name)
		return
	}
	if bytes.Contains(binary, []byte("test.once")) || bytes.Contains(binary, []byte("test.sleep")) {
		t.Errorf("%s includes the agent fixture commands", name)
	}
	image, err := elf.NewFile(bytes.NewReader(binary))
	if err != nil {
		t.Fatal(err)
	}
	if image.Section(".symtab") != nil || image.Section(".debug_info") != nil {
		t.Errorf("%s is not stripped", name)
	}
	for _, program := range image.Progs {
		if program.Type == elf.PT_INTERP || program.Type == elf.PT_DYNAMIC {
			t.Errorf("%s requires dynamic linking", name)
		}
	}
}

func TestS0_DIST_5_AgentCommand(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "run", ".", "version")
	cmd.Dir = "../../cmd/agent"
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "watchet-agent dev (commit unknown, built unknown, "+runtime.Version()+")" {
		t.Fatalf("version: %s (%v)", out, err)
	}
	cmd = exec.CommandContext(t.Context(), "go", "run", ".", "bad-command")
	cmd.Dir = "../../cmd/agent"
	out, err = cmd.CombinedOutput()
	if err == nil || string(out) != "usage: watchet-agent run | enroll | uninstall | version | licenses | backup setup | backup password | dump-check | docker-exec\nexit status 2\n" {
		t.Fatalf("usage: %s (%v)", out, err)
	}
}
