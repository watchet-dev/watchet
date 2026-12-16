//go:build installtest && itest

package install

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/installer"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
	"github.com/watchet-dev/watchet/test/hubtest"
)

type container struct {
	t    *testing.T
	name string
}

func docker(ctx context.Context, input string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = strings.NewReader(input)
	raw, err := cmd.CombinedOutput()
	return redact.String(string(raw)), err
}

func dockerOK(t *testing.T, input string, args ...string) string {
	t.Helper()
	ctx, cancel := clock.WithTimeout(t.Context(), clock.Real(), 3*time.Minute)
	defer cancel()
	out, err := docker(ctx, input, args...)
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", args[0], err, out)
	}
	return strings.TrimSpace(out)
}

func (c container) exec(input string, args ...string) (string, error) {
	ctx, cancel := clock.WithTimeout(c.t.Context(), clock.Real(), 30*time.Second)
	defer cancel()
	return docker(ctx, input, append([]string{"exec", "-i", c.name}, args...)...)
}

func (c container) sh(script string, args ...string) string {
	c.t.Helper()
	return dockerOK(c.t, "", append([]string{"exec", c.name, "sh", "-ec", script, "sh"}, args...)...)
}

func cleanupDocker(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.WithoutCancel(t.Context()), clock.Real(), 30*time.Second)
	defer cancel()
	if output, err := docker(ctx, "", args...); err != nil && !strings.Contains(output, "No such container:") {
		t.Errorf("docker cleanup: %v: %s", err, output)
	}
}

func TestS1_A15_InstallUpgradeRotateAndUninstall(t *testing.T) {
	if os.Getenv("WATCHET_INSTALLTEST") != "1" {
		t.Skip("run through make installtest")
	}
	gateway := dockerOK(t, "", "network", "inspect", "bridge", "--format", "{{(index .IPAM.Config 0).Gateway}}")
	if ip := net.ParseIP(gateway); ip == nil || !ip.IsPrivate() {
		t.Fatalf("Docker bridge must have a private gateway: %q", gateway)
	}
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	name := "watchet-installtest-" + hex.EncodeToString(suffix[:])
	t.Log("building Debian systemd fixture")
	dockerOK(t, "", "build", "--progress=plain", "-t", name, ".")
	t.Cleanup(func() { cleanupDocker(t, "image", "rm", name) })
	t.Cleanup(func() { cleanupDocker(t, "rm", "-f", name) })
	dockerOK(t, "", "run", "--name", name, "--detach", "--tty", "--cgroupns=host",
		"--mount", "type=bind,src=/sys/fs/cgroup,dst=/sys/fs/cgroup",
		"--env", "SYSTEMD_LOG_TARGET=console",
		"--tmpfs", "/run", "--tmpfs", "/run/lock", "--tmpfs", "/tmp", name)
	c := container{t, name}
	t.Log("waiting for systemd")
	poll(t, 15*time.Second, func() bool {
		state, _ := c.exec("", "systemctl", "is-system-running")
		return strings.TrimSpace(state) == "running" || strings.TrimSpace(state) == "degraded"
	}, func() string {
		state, err := c.exec("", "systemctl", "is-system-running")
		exit := dockerOK(t, "", "inspect", "--format", "{{.State.ExitCode}} {{.State.Error}}", name)
		return fmt.Sprintf("systemd did not start (container exit %s): %v: %s; container logs: %s",
			exit, err, state, dockerOK(t, "", "logs", name))
	})

	h := hubtest.New(t, "watchet")
	_, port, err := net.SplitHostPort(h.Address)
	if err != nil {
		t.Fatal(err)
	}
	machine := "http://" + net.JoinHostPort(gateway, port)
	h.Env = append(h.Env, "WATCHET_HTTP=0.0.0.0:"+port, "WATCHET_MACHINE_URL="+machine)
	h.StartReady(15 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	var workspace struct{ ID string }
	h.Do(admin, http.MethodPost, hubtest.API+"/workspaces", map[string]string{"name": "Installer", "slug": "installer"}).
		Want(t, 201, "").Decode(t, &workspace)
	workspacePath := hubtest.API + "/w/installer"
	route := workspacePath + "/servers"
	var issue struct {
		Code   string `json:"enroll_code"`
		Server struct{ ID string }
	}
	t.Log("enrolling and connecting the service")
	h.Do(admin, http.MethodPost, route, map[string]string{"name": "Installer agent"}).Want(t, 201, "").Decode(t, &issue)
	c.sh("mkdir -p /etc/watchet && useradd --system watchet")
	release := releaseServer(t, gateway, nil)
	install := func(code string) {
		const script = "read -r code; curl -fsS \"$1/releases/download/vtest/install-agent.sh\" -o /tmp/install.sh; if [ -n \"$code\" ]; then set -- --hub \"$2\" --enroll \"$code\"; else set --; fi; sh /tmp/install.sh \"$@\""
		out, err := c.exec(code+"\n", "sh", "-ec", script, "sh", release, machine)
		if err != nil {
			t.Fatalf("install failed: %v\n%s", err, out)
		}
		// S1-INS-6: one line on success, no systemctl status dump.
		if !strings.Contains(out, " is running. The server shows up online in the hub once it connects.") || strings.Contains(out, "Loaded:") {
			t.Fatalf("install output:\n%s", out)
		}
	}
	install(issue.Code)
	t.Run("S1_A9_EnrollCLI", func(t *testing.T) {
		var cliIssue struct {
			Code string `json:"enroll_code"`
		}
		h.Do(admin, http.MethodPost, route, map[string]string{"name": "Standalone enrollment"}).
			Want(t, 201, "").Decode(t, &cliIssue)
		const script = `read -r code
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
/usr/local/bin/watchet-agent enroll --hub-url "$1" --code "$code" --config-dir "$dir"
[ "$(stat -c %a "$dir/agent.env")" = 640 ]`
		out, err := c.exec(cliIssue.Code+"\n", "sh", "-ec", script, "sh", machine)
		if err != nil {
			t.Fatalf("standalone enrollment or file mode check failed: %v: %s", err, out)
		}
	})
	server := route + "/" + issue.Server.ID
	connected := func() {
		poll(t, 15*time.Second, func() bool {
			var state struct{ Connected bool }
			h.Do(admin, http.MethodGet, server, nil).Want(t, 200, "").Decode(t, &state)
			return state.Connected
		}, func() string { return "agent did not connect" })
	}
	connected()
	c.sh("test ! -e /usr/local/lib/watchet-agent/restic; test ! -e /etc/systemd/system/watchet-agent.service.d/backup.conf")
	c.sh("systemctl is-active --quiet watchet-agent; [ \"$(systemctl show --value -p User watchet-agent)\" = watchet-agent ]; ! runuser -u watchet-agent -- test -w /etc/watchet-agent")
	t.Run("S7_A1_RollbackAfterTimeout", func(*testing.T) {
		// Simulate the state immediately after a swap, without publishing a release.
		// The previous binary gets trailing bytes (still runnable) so the test can tell it apart.
		c.sh(`systemctl stop watchet-agent
cp /usr/local/bin/watchet-agent /run/previous-agent
printf rollback-marker >>/run/previous-agent
mkdir -p /run/systemd/system/watchet-agent.service.d
cat >/run/systemd/system/watchet-agent.service.d/test.conf <<'EOF'
[Service]
TimeoutStartSec=5
ExecStartPre=+/bin/sh -ec 'if test -f /run/simulate-update; then rm /run/simulate-update; cp /run/previous-agent /usr/local/bin/watchet-agent.previous; fi'
EOF
touch /run/simulate-update
systemctl daemon-reload
if systemctl start watchet-agent; then exit 1; fi
test -e /usr/local/bin/watchet-agent.previous
rm /run/systemd/system/watchet-agent.service.d/test.conf
systemctl daemon-reload
systemctl restart watchet-agent
test ! -e /usr/local/bin/watchet-agent.previous
[ "$(sha256sum </usr/local/bin/watchet-agent)" = "$(sha256sum </run/previous-agent)" ]`)
		connected()
	})
	t.Run("S7_UPD_3_CrashBetweenBackupAndSwap", func(*testing.T) {
		// A crash after the backup link and before the swap leaves both names on one file.
		c.sh(`systemctl stop watchet-agent
ln /usr/local/bin/watchet-agent /usr/local/bin/watchet-agent.previous
systemctl start watchet-agent
test ! -e /usr/local/bin/watchet-agent.previous`)
		connected()
	})
	before := c.sh("systemctl show --value -p InvocationID watchet-agent")
	generation := tokenGeneration(t, h.Dir, issue.Server.ID)
	t.Log("upgrading without changing the token, while a remote update waits for confirmation")
	c.sh("printf stale >/usr/local/bin/watchet-agent.previous")
	install("")
	c.sh("test ! -e /usr/local/bin/watchet-agent.previous")
	connected()
	if tokenGeneration(t, h.Dir, issue.Server.ID) != generation || before == c.sh("systemctl show --value -p InvocationID watchet-agent") {
		t.Fatal("upgrade did not preserve the token and restart the unit")
	}
	var rotation struct {
		Code string `json:"enroll_code"`
	}
	confirm := h.Confirm(admin, hubtest.Password, "server.rotate_token", issue.Server.ID)
	h.Do(admin, http.MethodPost, server+"/rotate-token", nil, "X-Watchet-Confirm", confirm).Want(t, 200, "").Decode(t, &rotation)
	install(rotation.Code)
	connected()
	if tokenGeneration(t, h.Dir, issue.Server.ID) != generation+2 {
		t.Fatal("rotated token generation did not advance")
	}
	testBackupUpgrade(t, c, gateway, release)

	t.Log("uninstalling the service and checking the checksum refusal")
	c.sh("sh /tmp/install.sh --uninstall; sh /tmp/install.sh --uninstall; test -d /etc/watchet; getent passwd watchet >/dev/null; ! getent passwd watchet-agent; ! getent group watchet-agent; test ! -e /etc/systemd/system/watchet-agent.service; test ! -e /usr/local/bin/watchet-agent; test ! -e /etc/watchet-agent; test ! -e /var/lib/watchet-agent; test ! -e /usr/local/lib/watchet-agent")
	zero := strings.Repeat("0", 64)
	bad := releaseServer(t, gateway, &installer.Checksums{AMD64: zero, ARM64: zero, ARMv7: zero})
	// The script spends the code before the download (S1-INS-5), so the refusal needs a code the hub accepts.
	var badIssue struct {
		Code string `json:"enroll_code"`
	}
	h.Do(admin, http.MethodPost, route, map[string]string{"name": "Bad checksum"}).Want(t, 201, "").Decode(t, &badIssue)
	const badScript = "read -r code; curl -fsS \"$1/releases/download/vtest/install-agent.sh\" -o /tmp/bad.sh && sh /tmp/bad.sh --hub \"$2\" --enroll \"$code\""
	output, err := c.exec(badIssue.Code+"\n", "sh", "-ec", badScript, "sh", bad, machine)
	if err == nil || !strings.Contains(output, "agent checksum mismatch") {
		t.Fatalf("bad checksum was not refused: %v: %s", err, output)
	}
	c.sh("test ! -e /usr/local/bin/watchet-agent")
}

func testBackupUpgrade(t *testing.T, c container, gateway, releaseOrigin string) {
	t.Helper()
	compress := exec.CommandContext(t.Context(), "bzip2", "-c")
	compress.Stdin = strings.NewReader("#!/bin/sh\necho 'restic " + installer.ResticVersion + " fixture'\n")
	release, err := compress.Output()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(gateway, "0"))
	if err != nil {
		t.Fatal(err)
	}
	fixture := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/archive" {
			_, _ = w.Write(release)
			return
		}
		http.Redirect(w, r, "/archive", http.StatusFound)
	}))
	_ = fixture.Listener.Close()
	fixture.Listener = listener
	fixture.StartTLS()
	t.Cleanup(fixture.Close)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fixture.Certificate().Raw})
	// httptest's certificate covers the fixture's DNS name. Resolve it to the bridge in this container.
	addr, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.sh("printf '%s example.com\n' \"$1\" >> /etc/hosts", addr)
	requestURL := "https://example.com:" + port
	script := c.sh("curl -fsS \"$1/releases/download/vtest/install-agent.sh\"", releaseOrigin)
	script = strings.ReplaceAll(script, "https://github.com", requestURL)
	for _, pin := range installer.ResticSHA256 {
		script = strings.ReplaceAll(script, pin, fmt.Sprintf("%x", sha256.Sum256(release)))
	}
	if out, err := c.exec(string(cert), "sh", "-ec", "cat >/tmp/restic-ca.pem"); err != nil {
		t.Fatalf("install test CA: %v %s", err, out)
	}
	for range 2 {
		const invoke = "env NO_PROXY=example.com CURL_CA_BUNDLE=/tmp/restic-ca.pem sh -s -- --backup"
		out, err := c.exec(script, "sh", "-ec", invoke)
		if err != nil || !strings.Contains(out, "Run watchet-agent backup setup") {
			t.Fatalf("installer backup upgrade: %v %s", err, out)
		}
	}
	c.sh(`test "$(stat -c %a:%U:%G /var/cache/watchet-agent)" = 700:watchet-agent:watchet-agent
test "$(stat -c %a:%U:%G /etc/watchet-agent/secrets)" = 750:root:watchet-agent
test "$(stat -c %a:%U /usr/local/lib/watchet-agent/restic)" = 755:root
grep -Fx 'ExecReload=/bin/kill -HUP $MAINPID' /etc/systemd/system/watchet-agent.service.d/backup.conf`)
}

func poll(t *testing.T, budget time.Duration, check func() bool, diagnostic func() string) {
	t.Helper()
	c := clock.Real()
	ctx, cancel := clock.WithTimeout(t.Context(), c, budget)
	defer cancel()
	for !check() {
		if c.Sleep(ctx, 100*time.Millisecond) != nil {
			t.Fatal(diagnostic())
		}
	}
}

// releaseServer stands in for GitHub: as the release vtest, it serves the agents `make agents` left in
// dist/release and an install script rendered for this server. sums overrides the agents' checksums in the script.
func releaseServer(t *testing.T, host string, sums *installer.Checksums) string {
	t.Helper()
	listener, err := net.Listen("tcp4", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + listener.Addr().String()
	if u, err := http.NewRequest(http.MethodGet, origin, nil); err != nil || !proto.PlainAllowed(u.URL) {
		t.Fatal("invalid release fixture origin")
	}
	agents := map[string][]byte{}
	for _, arch := range []string{"amd64", "arm64", "armv7"} {
		data, err := os.ReadFile("../../dist/release/watchet-agent-" + arch)
		if err != nil {
			t.Fatalf("release agents (make agents): %v", err)
		}
		agents["watchet-agent-"+arch] = data
	}
	if sums == nil {
		sum := func(arch string) string { return fmt.Sprintf("%x", sha256.Sum256(agents["watchet-agent-"+arch])) }
		sums = &installer.Checksums{AMD64: sum("amd64"), ARM64: sum("arm64"), ARMv7: sum("armv7")}
	}
	script, err := installer.Render(origin, "test", *sums)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _ := strings.CutPrefix(r.URL.Path, "/releases/download/vtest/")
		if name == "install-agent.sh" {
			_, _ = w.Write(script)
		} else if agent, ok := agents[name]; ok {
			_, _ = w.Write(agent)
		} else {
			http.NotFound(w, r)
		}
	}))
	if err := server.Listener.Close(); err != nil {
		t.Fatal(err)
	}
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return origin
}

func tokenGeneration(t *testing.T, dir, id string) int64 {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dir+"/watchet.db?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var generation int64
	if err := db.QueryRowContext(t.Context(), "SELECT token_gen FROM servers WHERE id=?", id).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	return generation
}
