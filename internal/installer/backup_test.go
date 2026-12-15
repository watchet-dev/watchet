package installer

import (
	"crypto/sha256"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// The fake server stands in for GitHub: the agent and restic both come through a redirect, as release assets do.
func TestS5_INS_1_S5_INS_4_S8_INS_1_S8_INS_2_ReleaseDownloadsAndChecksums(t *testing.T) {
	root := t.TempDir()
	agent := "#!/bin/sh\nexit 0\n"
	restic := "#!/bin/sh\nprintf '%s\\n' 'restic " + ResticVersion + " fixture'\n"
	compress := exec.CommandContext(t.Context(), "bzip2", "-c")
	compress.Stdin = strings.NewReader(restic)
	release, err := compress.Output()
	if err != nil {
		t.Fatal(err)
	}
	var redirects, archives, agents atomic.Int64
	var badArchive atomic.Bool
	hub := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/releases/download/vtest/watchet-agent-amd64":
			http.Redirect(w, r, "/download/agent", http.StatusFound)
		case r.URL.Path == "/download/agent":
			agents.Add(1)
			_, _ = w.Write([]byte(agent))
		case strings.HasPrefix(r.URL.Path, "/restic/restic/releases/"):
			redirects.Add(1)
			http.Redirect(w, r, "/download/verified.bz2", http.StatusFound)
		case r.URL.Path == "/download/verified.bz2":
			archives.Add(1)
			if badArchive.Load() {
				_, _ = w.Write([]byte("bad archive"))
				return
			}
			_, _ = w.Write(release)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(hub.Close)
	ca := filepath.Join(root, "ca.pem")
	putInstallFixture(t, ca, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: hub.Certificate().Raw})), 0o600)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(agent)))
	script, err := Render(hub.URL, "test", Checksums{hash, hash, hash})
	if err != nil {
		t.Fatal(err)
	}
	envPaths := strings.NewReplacer(
		"https://github.com", hub.URL, ResticSHA256["amd64"], fmt.Sprintf("%x", sha256.Sum256(release)),
		"/usr/local", root+"/usr/local", "/etc/", root+"/etc/", "/var/", root+"/var/",
	)
	scriptPath := filepath.Join(root, "install.sh")
	putInstallFixture(t, scriptPath, envPaths.Replace(string(script)), 0o600)
	for _, dir := range []string{"usr/local/bin", "etc/systemd/system", "bin"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(root, "bin")
	for _, tool := range []string{"curl", "sha256sum", "cat", "mv", "mktemp", "rm"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	install, err := exec.LookPath("install")
	if err != nil {
		t.Fatal(err)
	}
	putInstallFixture(t, filepath.Join(bin, "install"), "#!/bin/sh\n"+
		"if [ \"$1\" = -d ]; then directory=-d; shift; else directory=; fi\n"+
		"mode=$2; shift 6\nexec "+install+" $directory -m \"$mode\" \"$@\"\n", 0o700)
	for tool, cmd := range map[string]string{"id": "echo 0", "uname": "echo x86_64", "getent": "exit 0", "systemctl": "exit 0"} {
		putInstallFixture(t, filepath.Join(bin, tool), "#!/bin/sh\n"+cmd+"\n", 0o700)
	}
	runArgs := func(args ...string) (string, error) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "/bin/sh", append([]string{scriptPath}, args...)...)
		cmd.Env = []string{"PATH=" + bin, "CURL_CA_BUNDLE=" + ca, "NO_PROXY=127.0.0.1", "TMPDIR=" + root}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	run := func(option ...string) (string, error) {
		t.Helper()
		return runArgs(append([]string{"--enroll", "fixture", "--hub", "https://hub.test"}, option...)...)
	}
	dest := filepath.Join(root, "usr/local/lib/watchet-agent/restic")
	assertMissing := func(path string) {
		t.Helper()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected no file at %s", path)
		}
	}
	if output, err := runArgs("--enroll", "fixture"); err == nil || !strings.Contains(output, "--enroll needs --hub") {
		t.Fatalf("enroll without hub: %v %s", err, output)
	}
	assertMissing(filepath.Join(root, "usr/local/bin/watchet-agent"))
	if output, err := run("--backup"); err == nil || !strings.Contains(output, "bzip2 is required for --backup") {
		t.Fatalf("missing bzip2: %v %s", err, output)
	}
	assertMissing(dest)
	bzip2, err := exec.LookPath("bzip2")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bzip2, filepath.Join(bin, "bzip2")); err != nil {
		t.Fatal(err)
	}
	badArchive.Store(true)
	if output, err := run("--backup"); err == nil || !strings.Contains(output, "restic checksum mismatch") {
		t.Fatalf("checksum refusal: %v %s", err, output)
	}
	assertMissing(dest)
	assertMissing(filepath.Join(root, "usr/local/bin/watchet-agent"))
	badArchive.Store(false)
	if output, err := run(); err != nil || strings.Contains(output, "backup setup") {
		t.Fatalf("plain install: %v %s", err, output)
	}
	assertMissing(dest)
	for range 2 {
		if output, err := run("--backup"); err != nil || !strings.Contains(output, "Run watchet-agent backup setup") {
			t.Fatalf("backup install: %v %s", err, output)
		}
	}
	if agents.Load() != 3 {
		t.Fatalf("agent downloads: %d", agents.Load())
	}
	if redirects.Load() != 2 || archives.Load() != 2 {
		t.Fatalf("restic downloads: %d redirects and %d archives", redirects.Load(), archives.Load())
	}
	data, err := os.ReadFile(dest)
	if err != nil || string(data) != restic {
		t.Fatal("verified restic was not installed")
	}
	for path, mode := range map[string]os.FileMode{
		"usr/local/lib/watchet-agent/restic": 0o755,
		"var/cache/watchet-agent":            0o700, "etc/watchet-agent/secrets": 0o750,
		"etc/systemd/system/watchet-agent.service.d/backup.conf": 0o644,
	} {
		info, err := os.Stat(filepath.Join(root, path))
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("incorrect mode for %s", path)
		}
	}
}

func putInstallFixture(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}
