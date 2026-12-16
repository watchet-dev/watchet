package installer

import (
	"crypto/sha256"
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
	var hubURL string
	hub := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/watchet/agent/enroll":
			fmt.Fprintf(w, "WATCHET_HUB_URL=%s\nWATCHET_AGENT_TOKEN=%s\n", hubURL, fixtureToken)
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
	hubURL = hub.URL
	f := newScriptFixture(t, hub, agent, "https://github.com", hub.URL, ResticSHA256["amd64"], fmt.Sprintf("%x", sha256.Sum256(release)))
	run := func(option ...string) (string, error) {
		t.Helper()
		return f.run(append([]string{"--enroll", fixtureCode, "--hub", hub.URL}, option...)...)
	}
	dest := "usr/local/lib/watchet-agent/restic"
	if output, err := f.run("--enroll", fixtureCode); err == nil || !strings.Contains(output, "--enroll needs --hub") {
		t.Fatalf("enroll without hub: %v %s", err, output)
	}
	f.missing("usr/local/bin/watchet-agent")
	if output, err := run("--backup"); err == nil || !strings.Contains(output, "bzip2 is required for --backup") {
		t.Fatalf("missing bzip2: %v %s", err, output)
	}
	f.missing(dest)
	f.link("bzip2")
	badArchive.Store(true)
	if output, err := run("--backup"); err == nil || !strings.Contains(output, "restic checksum mismatch") {
		t.Fatalf("checksum refusal: %v %s", err, output)
	}
	f.missing(dest)
	f.missing("usr/local/bin/watchet-agent")
	badArchive.Store(false)
	if output, err := run(); err != nil || strings.Contains(output, "backup setup") {
		t.Fatalf("plain install: %v %s", err, output)
	}
	f.missing(dest)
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
	data, err := os.ReadFile(filepath.Join(f.root, dest))
	if err != nil || string(data) != restic {
		t.Fatal("verified restic was not installed")
	}
	for path, mode := range map[string]os.FileMode{
		dest:                      0o755,
		"var/cache/watchet-agent": 0o700, "etc/watchet-agent/secrets": 0o750,
		"etc/systemd/system/watchet-agent.service.d/backup.conf": 0o644,
	} {
		info, err := os.Stat(filepath.Join(f.root, path))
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
