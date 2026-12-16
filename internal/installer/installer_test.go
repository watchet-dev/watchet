package installer

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/agent/release"
)

func fixtureChecksums() Checksums {
	return Checksums{AMD64: strings.Repeat("a", 64), ARM64: strings.Repeat("b", 64), ARMv7: strings.Repeat("c", 64)}
}

// WATCHET_RENDER_INSTALL writes the rendered fixture to a path: make lint runs shellcheck on it, and pointing it
// at testdata/install-agent.sh.golden refreshes the fixture after a template change.
func TestS8_INS_1_RenderGolden(t *testing.T) {
	rendered, err := Render("http://127.0.0.1:9000", "1.2.3+test", fixtureChecksums())
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("WATCHET_RENDER_INSTALL"); path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, rendered, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/install-agent.sh.golden")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rendered, want) {
		t.Fatal("rendered script differs from the fixture")
	}
}

func TestS8_INS_1_InvalidRenderHasNoScript(t *testing.T) {
	for _, tc := range []struct {
		base, version string
		sums          Checksums
	}{
		{"https://example.test';echo", "dev", fixtureChecksums()},
		{"https://example.test/a b", "dev", fixtureChecksums()},
		{"https://example.test/repo/", "dev", fixtureChecksums()},
		{"https://example.test/repo?x=1", "dev", fixtureChecksums()},
		{"https://example.test/re%27po", "dev", fixtureChecksums()},
		{"http://example.test", "dev", fixtureChecksums()},
		{"HTTP://127.0.0.1:8080", "dev", fixtureChecksums()},
		{"https://example.test", "dev;echo", fixtureChecksums()},
		{"https://example.test", "dev", Checksums{}},
	} {
		if script, err := Render(tc.base, tc.version, tc.sums); err == nil || script != nil {
			t.Errorf("Render(%q, %q) gave a script", tc.base, tc.version)
		}
	}
}

func TestS1_INS_2_S1_INS_4_S1_INS_5_S1_INS_6_S1_INS_7_S8_INS_1_S8_INS_2_InstallScriptContract(t *testing.T) {
	script, err := Render(release.Repository, "1.2.3", fixtureChecksums())
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"#!/bin/sh\nset -eu", "--enroll", "--hub", "--docker", "--backup", "--uninstall",
		"base='" + release.Repository + "'", "version='1.2.3'",
		`"$base/releases/download/v$version/watchet-agent-$arch"`,
		`--max-redirs 5 --proto "=$scheme" --proto-redir "=$scheme"`,
		"systemd required", "sha256sum", "The checksum proves the download was not corrupted, not who built it.",
		"curl -q ", `if [ "$scheme" = http ]; then set -- --noproxy '*'; fi`,
		"members of the docker group are root-equivalent on this host", "first install needs --enroll",
		"--enroll needs --hub", "--data-binary @-", `"$hub/api/watchet/agent/enroll"`, "\nmain \"$@\"\n",
		"ProtectSystem=strict", "ProtectHome=read-only", "NoNewPrivileges=yes", "PrivateTmp=yes",
		"ReadWritePaths=/var/lib/watchet-agent",
		"systemctl restart watchet-agent", "/usr/local/bin/watchet-agent uninstall",
		"systemctl is-active --quiet watchet-agent", "is running. The server shows up online in the hub once it connects.",
		"watchet-agent did not start",
	} {
		if !bytes.Contains(script, []byte(text)) {
			t.Errorf("script missing %q", text)
		}
	}
}

func TestS5_INS_1_S5_INS_2_S5_INS_3_S5_INS_4_RenderBackup(t *testing.T) {
	script, err := Render(release.Repository, "1.2.3", fixtureChecksums())
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"restic_version='" + ResticVersion + "'",
		"restic_expected='" + ResticSHA256["amd64"] + "'",
		"restic_expected='" + ResticSHA256["arm64"] + "'",
		"restic_expected='" + ResticSHA256["arm"] + "'",
		"https://github.com/restic/restic/releases/download/v",
		"--max-redirs 5 --proto '=https' --proto-redir '=https'",
		"bzip2 is required for --backup", "restic checksum mismatch",
		"0700 -o watchet-agent -g watchet-agent /var/cache/watchet-agent",
		"0750 -o root -g watchet-agent /etc/watchet-agent/secrets",
		"ReadWritePaths=/var/cache/watchet-agent", "ExecReload=/bin/kill -HUP $MAINPID",
		"Run watchet-agent backup setup now? [y/N]", "Docker database sources need --docker",
	} {
		if !bytes.Contains(script, []byte(text)) {
			t.Errorf("script missing %q", text)
		}
	}
}
