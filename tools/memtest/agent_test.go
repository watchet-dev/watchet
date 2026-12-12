//go:build memtest

package memtest

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/test/hubtest"
)

// serversRoute is the servers API of a workspace the admin created through the API, which made them its owner.
func serversRoute(slug string) string { return hubtest.API + "/w/" + slug + "/servers" }

// joinWorkspace makes the admin a developer of a workspace seeded in the database, then returns its servers API.
func joinWorkspace(t *testing.T, h *hubtest.Hub, c *http.Client, slug, id string) string {
	t.Helper()
	confirm := h.Confirm(c, hubtest.Password, "member.self", id)
	h.Do(c, http.MethodPost, hubtest.API+"/w/"+slug+"/members/self", map[string]string{"role": "developer"}, "X-Watchet-Confirm", confirm).Want(t, 200, "")
	return serversRoute(slug)
}

func provision(t *testing.T, h *hubtest.Hub, c *http.Client, route, name string) servers.Enrolled {
	t.Helper()
	var issue servers.Enrollment
	h.Do(c, http.MethodPost, route, map[string]string{"name": name}).Want(t, 201, "").Decode(t, &issue)
	var enrolled servers.Enrolled
	h.Do(h.Client(), http.MethodPost, hubtest.API+"/agent/enroll", map[string]string{"code": issue.Code, "hostname": name}).
		Want(t, 200, "").Decode(t, &enrolled)
	return enrolled
}

func connected(t *testing.T, h *hubtest.Hub, c *http.Client, route string, count int) bool {
	t.Helper()
	var page struct{ Items []servers.Server }
	h.Do(c, http.MethodGet, route, nil).Want(t, 200, "").Decode(t, &page)
	if len(page.Items) != count {
		return false
	}
	for _, item := range page.Items {
		if !item.Connected {
			return false
		}
	}
	return true
}

func TestS1_3_AgentsProfile(t *testing.T) {
	t.Parallel()
	h := hubtest.New(t, "watchet-agents")
	h.StartReady(3 * time.Second)
	h.CreateAdmin(h.Client())
	h.Stop()
	seedAlerting(t, h.Dir)
	h.StartReady(3 * time.Second)
	c := h.Client()
	h.Login(c, hubtest.Email, hubtest.Password).Want(t, 200, "")
	route := joinWorkspace(t, h, c, "perf-one", "perf-w1")
	ctx, cancel := context.WithCancel(t.Context())
	var lifetimes []<-chan error
	t.Cleanup(func() {
		cancel()
		for _, lifetime := range lifetimes {
			<-lifetime
		}
	})
	for n := 1; n <= 10; n++ {
		name := fmt.Sprintf("memtest-agent-%d", n)
		agent := provision(t, h, c, route, name)
		ready := make(chan struct{})
		lifetime := make(chan error, 1)
		client := &conn.Client{
			Socket: "ws" + strings.TrimPrefix(h.Origin, "http") + "/api/watchet/agent/ws",
			Token:  agent.Token, Clock: clock.Real(), Modules: &module.Registry{},
			Hello: conn.Hello("dev", name, runtime.GOOS, runtime.GOARCH, 1),
			Ready: func() { close(ready) },
		}
		lifetimes = append(lifetimes, lifetime)
		go func() { lifetime <- client.Connect(ctx); close(lifetime) }()
		select {
		case <-ready:
		case err := <-lifetime:
			t.Fatalf("agent %d disconnected: %v", n, err)
		case <-time.After(3 * time.Second):
			t.Fatalf("agent %d did not reach welcome", n)
		}
	}
	t.Log("10 agents connected")
	_, rss := idle(t, h, c)
	if !connected(t, h, c, route, 10) {
		t.Fatal("agent sessions did not survive the measurement")
	}
	t.Logf("%s hub idle RSS with alerting and 10 agents: %d bytes", runtime.GOARCH, rss)
	if rss > 60*mb {
		t.Fatalf("hub idle RSS %d exceeds %d", rss, 60*mb)
	}
}

func releaseAgent(t *testing.T) string {
	t.Helper()
	arch := runtime.GOARCH
	if arch == "arm" {
		arch = "armv7"
	}
	file, err := os.Open(filepath.Join("../../internal/hub/agentdist/bin", arch+".gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	path := filepath.Join(t.TempDir(), "watchet-agent")
	binary, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	n, copyErr := io.Copy(binary, io.LimitReader(reader, 15*mb+1))
	closeErr := binary.Close()
	if copyErr != nil || closeErr != nil || n > 15*mb {
		t.Fatalf("agent artifact size %d, copy: %v, close: %v", n, copyErr, closeErr)
	}
	t.Logf("%s stripped agent binary: %d bytes", arch, n)
	return path
}

func TestS1_4_AgentProfile(t *testing.T) {
	t.Parallel()
	h := hubtest.New(t, "watchet-agents")
	h.StartReady(3 * time.Second)
	c := h.Client()
	h.CreateAdmin(c)
	h.Do(c, http.MethodPost, hubtest.API+"/workspaces", map[string]string{"name": "Agent", "slug": "bench-agent"}).Want(t, 201, "")
	route := serversRoute("bench-agent")
	agent := provision(t, h, c, route, "bench-agent")
	cmd := exec.CommandContext(t.Context(), releaseAgent(t), "run")
	env := slices.DeleteFunc(os.Environ(), func(s string) bool {
		return strings.HasPrefix(s, "WATCHET_") || strings.HasPrefix(s, "GOMEMLIMIT=") || strings.HasPrefix(s, "GOGC=")
	})
	cmd.Env = append(env, "WATCHET_HUB_URL="+h.Origin, "WATCHET_AGENT_TOKEN="+agent.Token, "WATCHET_AGENT_DATA_DIR="+t.TempDir())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	start := time.NewTimer(3 * time.Second)
	defer start.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !connected(t, h, c, route, 1) {
		select {
		case <-tick.C:
		case <-start.C:
			t.Fatal("release agent did not connect")
		case err := <-done:
			t.Fatalf("release agent exited: %v", err)
		}
	}
	t.Log("release agent connected")
	idle(t, h, c)
	if !connected(t, h, c, route, 1) {
		t.Fatal("release agent did not stay connected")
	}
	rss := readRSS(t, cmd.Process.Pid)
	t.Logf("%s agent idle RSS: %d bytes", runtime.GOARCH, rss)
	if rss > 15*mb {
		t.Fatalf("agent idle RSS %d exceeds %d", rss, 15*mb)
	}
}
