//go:build installtest && itest

package install

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/release"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/installer"
)

// composeEnv is the test's environment without the Compose variables that would point docker compose at another
// project.
func composeEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "COMPOSE_") {
			env = append(env, kv)
		}
	}
	return env
}

// compose runs docker compose in the install directory and returns its trimmed output.
func compose(t *testing.T, dir string, args ...string) string {
	t.Helper()
	ctx, cancel := clock.WithTimeout(t.Context(), clock.Real(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Dir = dir
	cmd.Env = composeEnv()
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out))
}

// runHubInstaller runs install-hub.sh without a terminal, as root's shell would after curl | sh, with the answers on
// standard input.
func runHubInstaller(t *testing.T, script, home string, answers ...string) string {
	t.Helper()
	ctx, cancel := clock.WithTimeout(t.Context(), clock.Real(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", script)
	cmd.Env = append(os.Environ(), "HOME="+home)
	cmd.Stdin = strings.NewReader(strings.Join(answers, "\n") + "\n")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install-hub.sh: %v\n%s", err, out)
	}
	return string(out)
}

// TestS13_A1_InstallHubFromRelease installs a hub from a published image (WATCHET_IT_HUB_VERSION, default latest)
// on 127.0.0.1, signs in with the printed password and reruns the installer.
func TestS13_A1_InstallHubFromRelease(t *testing.T) {
	if os.Getenv("WATCHET_INSTALLTEST") != "1" {
		t.Skip("run through make installtest")
	}
	version := os.Getenv("WATCHET_IT_HUB_VERSION")
	if version == "" {
		version = "latest"
	}
	rendered, err := installer.RenderHub(release.Repository, installer.HubImage, version)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	script := filepath.Join(root, "install-hub.sh")
	if err := os.WriteFile(script, rendered, 0o600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "hub")
	t.Cleanup(func() {
		ctx, cancel := clock.WithTimeout(context.WithoutCancel(t.Context()), clock.Real(), time.Minute)
		defer cancel()
		down := exec.CommandContext(ctx, "docker", "compose", "down")
		down.Dir = dir
		down.Env = composeEnv()
		if out, err := down.CombinedOutput(); err != nil {
			t.Errorf("docker compose down: %v\n%s", err, out)
		}
	})

	out := runHubInstaller(t, script, root, dir, "2", "127.0.0.1", port, "admin@example.com", "Install Test", "")
	match := regexp.MustCompile(`(?m)^  Password  (\S+)$`).FindStringSubmatch(out)
	if match == nil {
		t.Fatalf("no password in the output:\n%s", out)
	}
	origin := "http://127.0.0.1:" + port
	body := `{"email":"admin@example.com","password":"` + match[1] + `"}`
	request, err := http.NewRequestWithContext(t.Context(), "POST", origin+"/api/watchet/auth/login", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", origin)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("sign-in with the printed password: HTTP %d", response.StatusCode)
	}

	state := func() string {
		files := ""
		for _, name := range []string{"compose.yaml", "data/encryption.key"} {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			files += fmt.Sprintf("%x|", sha256.Sum256(data))
		}
		return files + compose(t, dir, "ps", "-q", "watchet") + "|" + compose(t, dir, "exec", "-T", "watchet", "/watchet", "user", "list")
	}
	before := state()
	again := runHubInstaller(t, script, root, dir)
	if !strings.Contains(again, "The hub is already installed in "+dir+": "+origin) {
		t.Fatalf("rerun:\n%s", again)
	}
	if after := state(); after != before {
		t.Fatalf("the rerun changed the install:\n%s\n%s", before, after)
	}
}
