//go:build proxytest

package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

// TestS0_DEP_2_Compose runs the owner's install, compose.yaml in the repo root, the way `make prod` and
// `make prod-admin` do: the container settings, the data dir owned by the caller, and a sign-in through the port.
func TestS0_DEP_2_Compose(t *testing.T) {
	data := t.TempDir()
	// As `make prod` creates it: the hub refuses a data dir that group or others can write.
	if err := os.Chmod(data, 0o700); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	project := "watchet-compose-" + strings.ToLower(db.NewID(clock.Real()))
	uid, gid := strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid())
	env := append(os.Environ(), "WATCHET_UID="+uid, "WATCHET_GID="+gid, "WATCHET_PORT="+port,
		"WATCHET_DATA="+data, "WATCHET_IMAGE="+project, "WATCHET_PUBLIC_URL=")
	compose := func(stdin string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "docker", append([]string{
			"compose", "--progress", "plain", "-p", project,
			"-f", "../../compose.yaml",
		}, args...)...)
		cmd.Env, cmd.Stdin = env, strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			logs := exec.CommandContext(t.Context(), "docker", "compose", "-p", project, "-f", "../../compose.yaml", "logs", "--no-log-prefix")
			logs.Env = env
			hubLog, _ := logs.CombinedOutput()
			t.Fatalf("docker compose %s: %v\n%s\nhub log:\n%s", args[0], err, out, hubLog)
		}
		return out
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", "compose", "-p", project, "-f", "../../compose.yaml", "down", "--rmi", "local")
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("clean up compose project: %v\n%s", err, out)
		}
	})
	t.Log("Building the image and starting compose.yaml")
	compose("", "up", "-d", "--build", "--wait")

	id := strings.TrimSpace(string(compose("", "ps", "-q", "watchet")))
	var hub struct {
		Config struct {
			User string
			Env  []string
		}
		HostConfig struct {
			ReadonlyRootfs       bool
			Tmpfs                map[string]string
			CapDrop, SecurityOpt []string
			RestartPolicy        struct{ Name string }
			Memory               int64
			PortBindings         map[string][]struct{ HostPort string }
		}
		Mounts []struct {
			Type, Source, Destination string
			RW                        bool
		}
	}
	inspect(t, id, &hub)
	if hub.Config.User != uid+":"+gid {
		t.Errorf("container user = %q, want %s:%s", hub.Config.User, uid, gid)
	}
	host := hub.HostConfig
	_, temp := host.Tmpfs["/tmp"]
	if !host.ReadonlyRootfs || !temp || !slices.Contains(host.CapDrop, "ALL") || host.RestartPolicy.Name != "unless-stopped" ||
		(!slices.Contains(host.SecurityOpt, "no-new-privileges:true") && !slices.Contains(host.SecurityOpt, "no-new-privileges=true")) {
		t.Errorf("hub isolation settings = %+v", host)
	}
	if bindings := host.PortBindings["8090/tcp"]; len(bindings) != 1 || bindings[0].HostPort != port {
		t.Errorf("port bindings = %+v, want %s:8090", host.PortBindings, port)
	}
	if supported := memoryLimitSupported(t); supported && host.Memory != 200<<20 {
		t.Errorf("container memory limit = %d, want %d", host.Memory, 200<<20)
	} else if !supported {
		t.Log("Docker reports MemoryLimit=false (memory cgroup unavailable); mem_limit not checked")
	}
	if !slices.ContainsFunc(hub.Mounts, func(m struct {
		Type, Source, Destination string
		RW                        bool
	},
	) bool {
		return m.Type == "bind" && m.Destination == "/data" && m.RW && filepath.Clean(m.Source) == filepath.Clean(data)
	}) {
		t.Errorf("mounts = %+v, want a writable bind mount of %s on /data", hub.Mounts, data)
	}
	origin := "http://localhost:" + port
	if !slices.Contains(hub.Config.Env, "WATCHET_PUBLIC_URL="+origin) {
		t.Errorf("public URL default missing from %v", hub.Config.Env)
	}
	info, err := os.Stat(filepath.Join(data, "watchet.db"))
	if err != nil {
		t.Fatal(err)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || strconv.Itoa(int(stat.Uid)) != uid {
		t.Errorf("watchet.db owner = %+v, want UID %s", info.Sys(), uid)
	}

	const email, password = "admin@compose.test", "Compose-Test-Only-42"
	if out := compose(password+"\n", "exec", "-T", "watchet", "/watchet", "user", "create-admin", email,
		"--name", "Compose Admin", "--password-stdin"); !bytes.Contains(out, []byte("Admin created")) {
		t.Fatalf("create-admin output: %s", out)
	}
	body, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "POST", origin+"/api/watchet/auth/login", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !slices.ContainsFunc(res.Cookies(), func(c *http.Cookie) bool {
		return c.Name == "wt_session" && c.Value != "" && !c.Secure && c.HttpOnly
	}) {
		t.Fatalf("sign-in through the published port: HTTP %d, cookies %v", res.StatusCode, res.Cookies())
	}
	t.Logf("signed in through %s with an http wt_session cookie", origin)
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

func inspect(t *testing.T, id string, out any) {
	t.Helper()
	raw, err := exec.CommandContext(t.Context(), "docker", "inspect", "--format", "{{json .}}", id).Output()
	if err != nil {
		t.Fatalf("docker inspect: %v", err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
}

func memoryLimitSupported(t *testing.T) bool {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", "info", "--format", "{{.MemoryLimit}}").Output()
	if err != nil {
		t.Fatalf("read Docker memory limit capability: %v", err)
	}
	supported, err := strconv.ParseBool(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("invalid Docker MemoryLimit capability: %v", err)
	}
	return supported
}
