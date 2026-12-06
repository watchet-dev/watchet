//go:build itest

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/metrics"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

type metricsFixture struct{ root, statfs string }

func newMetricsFixture(t *testing.T) metricsFixture {
	t.Helper()
	dir := t.TempDir()
	f := metricsFixture{root: dir, statfs: filepath.Join(dir, "statfs.json")}
	capture := "../../internal/agent/metrics/testdata/pi5/1"
	if err := os.CopyFS(dir, os.DirFS(capture)); err != nil {
		t.Fatal(err)
	}
	f.disk(t, 45)
	// Test-only counter advancement lets a process sample the captured layout on its normal clock.
	stop := make(chan struct{})
	deferCPU := make(chan struct{})
	t.Cleanup(func() { close(stop); <-deferCPU })
	go func() {
		defer close(deferCPU)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for i := 1; ; i++ {
			select {
			case <-stop:
				return
			case <-tick.C:
				raw := fmt.Appendf(nil, "cpu %d 0 %d %d 0 0 0 0\n", i*100, i*20, i*380)
				if err := writeReplacement(filepath.Join(dir, "proc/stat"), raw); err != nil {
					t.Error(err)
					return
				}
			}
		}
	}()
	return f
}

func writeReplacement(path string, data []byte) error {
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

func (f metricsFixture) disk(t *testing.T, used uint64) {
	t.Helper()
	data, err := json.Marshal(map[string]metrics.DiskStats{"/": {Blocks: 100, Free: 100 - used, Available: 100 - used, Fragment: 4096, Files: 400, FreeFiles: 300}})
	if err == nil {
		err = writeReplacement(f.statfs, data)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func metricsAcceptance(t *testing.T) alertHub {
	t.Helper()
	a := alertingHub(t)
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(target.Close)
	a.h.Do(a.admin, http.MethodPatch, api+"/settings", map[string]string{
		"netcheck_targets": strings.TrimPrefix(target.URL, "http://"),
	}).Want(t, 200, "")
	return a
}

func (a alertHub) createServer(t *testing.T, name string, docker bool) (path, code string) {
	t.Helper()
	var issue servers.Enrollment
	a.h.Do(a.admin, http.MethodPost, a.base+"/servers", map[string]string{"name": name}).Want(t, 201, "").Decode(t, &issue)
	path = a.base + "/servers/" + issue.Server.ID
	a.h.Do(a.admin, http.MethodPatch, path, map[string]any{
		"sample_interval_s": 5, "send_interval_s": 10, "disk_interval_s": 10, "docker_enabled": docker,
	}).Want(t, 200, "")
	return path, issue.Code
}

func (a alertHub) startMetricsAgent(t *testing.T, code string, fixture metricsFixture, socket string) agentProcess {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), agentBinary(t), "enroll", "--hub-url", a.h.Origin, "--code", code, "--config-dir", dir)
	cmd.Env = append(processEnv(), "WATCHET_TEST_ENROLL=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		refuseCanaries(t, "enroll output", output, []byte(code))
		t.Fatalf("metrics enrollment: %v (%s)", err, output)
	}
	binding := strings.Fields(string(mustRead(t, filepath.Join(dir, "agent.env"))))
	return startTestAgent(t, dir, append(binding, "WATCHET_TEST_METRICS_ROOT="+fixture.root,
		"WATCHET_TEST_STATFS="+fixture.statfs, "WATCHET_TEST_DOCKER_SOCKET="+socket)...)
}

type metricsLatest struct {
	Status string
	Sample *struct {
		CPU *float64
		Mem struct{ Pct *float64 }
	}
	Disks []struct {
		Mount string
		Pct   float64
	}
	Containers []struct{ Name, State string }
}

func (a alertHub) latest(t *testing.T, path string) metricsLatest {
	t.Helper()
	var item metricsLatest
	a.h.Do(a.admin, http.MethodGet, path+"/latest", nil).Want(t, 200, "").Decode(t, &item)
	return item
}

func (a alertHub) awaitIncident(t *testing.T, path string, agent agentProcess, kind, detail, state, reason string, limit time.Duration) {
	t.Helper()
	awaitAgentCondition(t, limit, agent, kind+" "+detail+" "+state, func() bool {
		items := a.findIncidents(t, path, kind, detail, state)
		return len(items) == 1 && (reason == "" || items[0].Cause == reason)
	})
}

func (a alertHub) awaitDisk(t *testing.T, path string, agent agentProcess, percent float64) {
	t.Helper()
	awaitAgentCondition(t, 22*time.Second, agent, "disk observation", func() bool {
		latest := a.latest(t, path)
		return len(latest.Disks) == 1 && latest.Disks[0].Pct == percent
	})
}

func (a alertHub) awaitContainers(t *testing.T, path string, agent agentProcess, want map[string]string) {
	t.Helper()
	awaitAgentCondition(t, 25*time.Second, agent, "container observation", func() bool {
		got := make(map[string]string)
		for _, item := range a.latest(t, path).Containers {
			got[item.Name] = item.State
		}
		return reflect.DeepEqual(got, want)
	})
}
