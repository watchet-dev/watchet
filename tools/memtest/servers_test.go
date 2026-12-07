//go:build memtest

package memtest

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/test/hostmetricstest"
	"github.com/watchet-dev/watchet/test/hubtest"
)

var (
	metricsProfile = flag.String("profile", "", "owner load profile: agent-metrics, servers, combined, errors, or backups")
	combinedPhase  = flag.String("phase", "default", "combined phase: default or max")
)

func TestS3_1_S3_2_AgentMetricsProfile(t *testing.T) {
	if *metricsProfile != "agent-metrics" {
		t.Skip("owner Pi profile, use -profile agent-metrics")
	}
	h, admin, route := profileHub(t)
	enrolled := provision(t, h, admin, route, "agent-metrics")
	h.Do(admin, http.MethodPatch, route+"/"+enrolled.ServerID, map[string]bool{"docker_enabled": true}).Want(t, 200, "")
	docker := hostmetricstest.StartDocker(t)
	root := agentProfileFiles(t, docker, 20)
	executable, err := filepath.Abs("../../dist/watchet-agent-test")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), executable, "run")
	cmd.Env = []string{
		"WATCHET_HUB_URL=" + h.Origin, "WATCHET_AGENT_TOKEN=" + enrolled.Token,
		"WATCHET_AGENT_DATA_DIR=" + t.TempDir(), "WATCHET_TEST_METRICS_ROOT=" + root, "WATCHET_TEST_DOCKER_SOCKET=" + docker.Path,
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	waitProfileContainers(t, h, admin, route+"/"+enrolled.ServerID, 20)
	clockTicks := userClockTicks(t)
	start, ticks := time.Now(), cpuTicks(t, cmd.Process.Pid)
	if err := clock.Real().Sleep(t.Context(), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	rss := readRSS(t, cmd.Process.Pid)
	cpu := 100 * float64(cpuTicks(t, cmd.Process.Pid)-ticks) / (time.Since(start).Seconds() * clockTicks)
	waitProfileContainers(t, h, admin, route+"/"+enrolled.ServerID, 20)
	t.Logf("%s agent metrics RSS %d bytes, mean one-core CPU %.3f%%", runtime.GOARCH, rss, cpu)
	if rss > 20*mb || cpu > 0.5 {
		t.Errorf("agent profile exceeded a provisional gate (RSS <= %d bytes, CPU <= 0.5%%)", 20*mb)
	}
}

func profileHub(t *testing.T) (*hubtest.Hub, *http.Client, string) {
	t.Helper()
	h := hubtest.New(t, "watchet-agents")
	h.StartReady(5 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	var w struct{ ID string }
	h.Do(admin, http.MethodPost, hubtest.API+"/workspaces", map[string]string{"name": "Stage 3", "slug": "stage3"}).
		Want(t, 201, "").Decode(t, &w)
	return h, admin, agentWorkspace(t, h, admin, "stage3", w.ID)
}

func agentProfileFiles(t *testing.T, docker *hostmetricstest.Docker, count int) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../internal/agent/metrics/testdata/pi5/1")); err != nil {
		t.Fatal(err)
	}
	states := make(map[string]string, count)
	for i := range count {
		name := fmt.Sprintf("container-%03d", i)
		states[name] = "running"
		dir := filepath.Join(root, "sys/fs/cgroup/system.slice", fmt.Sprintf("docker-%064x.scope", i+1))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for file, raw := range map[string]string{"cpu.stat": "usage_usec 24500\n", "memory.current": "5242880\n", "memory.max": "83886080\n"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	docker.Set(states)
	return root
}

func waitProfileContainers(t *testing.T, h *hubtest.Hub, admin *http.Client, path string, count int) {
	t.Helper()
	stop := time.Now().Add(45 * time.Second)
	for time.Now().Before(stop) {
		var latest struct {
			Status     string
			Containers []struct {
				State   string
				MemUsed *int64 `json:"mem_used"`
			}
		}
		h.Do(admin, http.MethodGet, path+"/latest", nil).Want(t, 200, "").Decode(t, &latest)
		if latest.Status == "online" && len(latest.Containers) == count && latest.Containers[0].MemUsed != nil {
			return
		}
		if err := clock.Real().Sleep(t.Context(), time.Second); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("agent did not deliver container observations")
}

func userClockTicks(t *testing.T) float64 {
	t.Helper()
	raw, err := exec.CommandContext(t.Context(), "getconf", "CLK_TCK").Output()
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil || ticks <= 0 {
		t.Fatal("invalid CLK_TCK", err)
	}
	return ticks
}

func cpuTicks(t *testing.T, pid int) uint64 {
	t.Helper()
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(raw[strings.LastIndexByte(string(raw), ')')+1:]))
	if len(fields) < 13 {
		t.Fatal("invalid process stat")
	}
	user, err := strconv.ParseUint(fields[11], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	system, err := strconv.ParseUint(fields[12], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return user + system
}

func TestS3_7_ServersProfile(t *testing.T) {
	if *metricsProfile != "servers" {
		t.Skip("owner Pi profile, use -profile servers")
	}
	h, admin, route := profileHub(t)
	_, idleRSS := idle(t, h, admin)
	agents := make([]*hostmetricstest.FakeAgent, 10)
	for i := range agents {
		agents[i] = provisionLoadAgent(t, h, admin, route, fmt.Sprintf("profile-%02d", i+1), i+1, 10, 30)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := startLoad(ctx, agents, func(int) hostmetricstest.Load {
		return hostmetricstest.Load{SampleEvery: 10 * time.Second, SendEvery: 30 * time.Second, Mounts: 2, Containers: 20}
	})
	defer finishLoad(t, cancel, finished)
	if err := clock.Real().Sleep(t.Context(), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	with := readRSS(t, h.PID())
	for _, agent := range agents {
		if len(agent.Replies()) < 18 {
			t.Errorf("%s did not complete the expected load", agent.Name)
		}
	}
	t.Logf("%s hub idle RSS %d bytes, with 10 agents %d bytes, increase %d bytes", runtime.GOARCH, idleRSS, with, with-idleRSS)
	if idleRSS > 60*mb || with-idleRSS > 10*mb {
		t.Errorf("server profile exceeded a provisional RSS gate")
	}
}

func provisionLoadAgent(t *testing.T, h *hubtest.Hub, admin *http.Client, route, name string, index, sample, send int) *hostmetricstest.FakeAgent {
	t.Helper()
	var issue servers.Enrollment
	h.Do(admin, http.MethodPost, route, map[string]string{"name": name}).Want(t, 201, "").Decode(t, &issue)
	id, token, err := hostmetricstest.Enroll(t.Context(), h.Client(), h.Origin, name, issue.Code, fmt.Sprintf("192.0.2.%d", index))
	if err != nil {
		t.Fatal(err)
	}
	h.Do(admin, http.MethodPatch, route+"/"+id, map[string]any{
		"docker_enabled": true, "sample_interval_s": sample, "send_interval_s": send, "disk_interval_s": send,
	}).Want(t, 200, "")
	return hostmetricstest.New(t, h.Client(), clock.Real(), h.Origin, name, id, token)
}

func startLoad(ctx context.Context, agents []*hostmetricstest.FakeAgent, plan func(int) hostmetricstest.Load) []chan error {
	finished := make([]chan error, len(agents))
	for i, agent := range agents {
		finished[i] = make(chan error, 1)
		go func() { finished[i] <- agent.Run(ctx, plan(i)) }()
	}
	return finished
}

func finishLoad(t *testing.T, cancel context.CancelFunc, finished []chan error) {
	t.Helper()
	cancel()
	for _, done := range finished {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}
