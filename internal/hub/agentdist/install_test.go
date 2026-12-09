package agentdist

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func fixtureChecksums() Checksums {
	return Checksums{AMD64: strings.Repeat("a", 64), ARM64: strings.Repeat("b", 64), ARMv7: strings.Repeat("c", 64)}
}

func TestS1_INS_1_RenderGolden(t *testing.T) {
	rendered, err := RenderInstall("http://127.0.0.1:9000", "1.2.3+test", fixtureChecksums())
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/install-agent.sh.golden")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rendered, want) {
		t.Fatal("rendered script differs from the fixture")
	}
	if path := os.Getenv("WATCHET_RENDER_INSTALL"); path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, rendered, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestS1_INS_1_InvalidRenderHasNoScript(t *testing.T) {
	for _, tc := range []struct {
		origin, version string
		sums            Checksums
	}{
		{"https://example.test';echo", "dev", fixtureChecksums()},
		{"http://example.test", "dev", fixtureChecksums()},
		{"HTTP://127.0.0.1:8080", "dev", fixtureChecksums()},
		{"https://example.test", "dev;echo", fixtureChecksums()},
		{"https://example.test", "dev", Checksums{}},
	} {
		r := httpx.NewRouter(httpx.RouterDeps{})
		r.Handle("GET /install-agent.sh", access.Public, serveInstall(func() string { return tc.origin }, tc.version, tc.sums))
		res := httptest.NewRecorder()
		r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/install-agent.sh", nil))
		if res.Code != 500 || strings.Contains(res.Body.String(), "#!/bin/sh") {
			t.Fatal(res.Code, res.Body.String())
		}
	}
}

func TestS1_INS_2_S1_INS_3_S1_INS_4_S1_INS_5_S1_INS_6_S1_INS_7_InstallScriptContract(t *testing.T) {
	script, err := RenderInstall("https://hub.test", "dev", fixtureChecksums())
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"#!/bin/sh\nset -eu", "--enroll", "--docker", "--backup", "--uninstall",
		"systemd required", "sha256sum", "--max-redirs 0", "The checksum proves the download was not corrupted, not who built it.",
		"curl -q ", `if [ "$scheme" = http ]; then set -- --noproxy '*'; fi`,
		"members of the docker group are root-equivalent on this host", "first install needs --enroll",
		"ProtectSystem=strict", "ProtectHome=read-only", "NoNewPrivileges=yes", "PrivateTmp=yes",
		"ReadWritePaths=/var/lib/watchet-agent",
		"systemctl restart watchet-agent", "/usr/local/bin/watchet-agent uninstall",
	} {
		if !bytes.Contains(script, []byte(text)) {
			t.Errorf("script missing %q", text)
		}
	}
}

func TestS5_INS_1_S5_INS_2_S5_INS_3_S5_INS_4_RenderBackup(t *testing.T) {
	script, err := RenderInstall("https://hub.test", "dev", fixtureChecksums())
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
