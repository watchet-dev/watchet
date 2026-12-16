package hostmetrics_test

import (
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/metrics"
	alertapi "github.com/watchet-dev/watchet/internal/hub/alerting/api"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/test/hostmetricstest"
)

// S3-A3 and S3-A5 on the fake clock (L2, owner 2026-12-16): the in-process agent runs the real metrics module
// against a scripted statfs and the fake Docker socket. On the real clock these scenarios only waited for agent
// intervals; the agent binary itself is covered by S3-A1.

type diskUsage struct{ used atomic.Uint64 }

func (d *diskUsage) StatFS(string) (metrics.DiskStats, error) {
	free := 100 - d.used.Load()
	return metrics.DiskStats{Blocks: 100, Free: free, Available: free, Fragment: 4096, Files: 400, FreeFiles: 300}, nil
}

type metricsServer struct {
	scenario
	path string
}

// metricsServer enrolls a server with the short intervals of the acceptance fixture and connects an agent that
// samples the Pi 5 capture through disk and, with a socket, the fake Docker daemon.
func (s scenario) metricsServer(name string, disk *diskUsage, socket string) metricsServer {
	s.t.Helper()
	id, token := s.provision(name)
	path := s.base + "/servers/" + id
	wantHTTP(s.t, s.f.Dev.Do(http.MethodPatch, path, map[string]any{
		"sample_interval_s": 5, "send_interval_s": 10, "disk_interval_s": 10, "docker_enabled": socket != "",
	}), 200)
	root := os.DirFS("../../agent/metrics/testdata/pi5/1")
	opts := metrics.Options{Clock: s.h.Clock(), Source: metrics.NewCollector(root, s.h.Clock(), nil, disk)}
	if socket != "" {
		opts.Docker = docker.New(root, socket, s.h.Clock(), nil)
	}
	agent := s.h.Agent(s.t, id, token, apptest.AgentModule(metrics.NewModule(opts)))
	if err := agent.Connect(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
	return metricsServer{s, path}
}

func (m metricsServer) incidents(kind, detail, state string) []alertapi.Incident {
	m.t.Helper()
	var page struct{ Items []alertapi.Incident }
	r := m.f.Dev.Do(http.MethodGet, m.base+"/incidents?source_type=server&source_id="+m.path[strings.LastIndex(m.path, "/")+1:], nil)
	wantHTTP(m.t, r, 200)
	r.Decode(&page)
	var found []alertapi.Incident
	for _, item := range page.Items {
		if item.Kind == kind && item.DetailID == detail && (state == "" || item.State == state) {
			found = append(found, item)
		}
	}
	return found
}

func (m metricsServer) awaitIncident(kind, detail, state, cause string) {
	m.t.Helper()
	m.until(2*time.Minute, func() bool {
		items := m.incidents(kind, detail, state)
		return len(items) == 1 && (cause == "" || items[0].Cause == cause)
	})
}

func (m metricsServer) latest() (disks map[string]float64, containers map[string]string) {
	m.t.Helper()
	var item struct {
		Disks []struct {
			Mount string
			Pct   float64
		}
		Containers []struct{ Name, State string }
	}
	m.f.Dev.Do(http.MethodGet, m.path+"/latest", nil).Decode(&item)
	disks, containers = map[string]float64{}, map[string]string{}
	for _, d := range item.Disks {
		disks[d.Mount] = d.Pct
	}
	for _, c := range item.Containers {
		containers[c.Name] = c.State
	}
	return disks, containers
}

func (m metricsServer) awaitContainers(want map[string]string) {
	m.t.Helper()
	m.until(time.Minute, func() bool {
		_, got := m.latest()
		return reflect.DeepEqual(got, want)
	})
}

func (s scenario) messages() int {
	s.t.Helper()
	n := 0
	for _, request := range s.h.Telegram().Requests() {
		if strings.HasSuffix(request.Path, "/sendMessage") {
			n++
		}
	}
	return n
}

func (s scenario) awaitMessages(n int) {
	s.t.Helper()
	s.until(time.Minute, func() bool { return s.messages() >= n })
	if got := s.messages(); got != n {
		s.t.Fatalf("Telegram messages = %d, want %d", got, n)
	}
}

func TestS3_A3_DiskHysteresis(t *testing.T) {
	s := newScenario(t)
	disk := new(diskUsage)
	disk.used.Store(91)
	m := s.metricsServer("disk-fixture", disk, "")
	m.awaitIncident("disk", "/", "open", "")
	s.awaitMessages(1)
	disk.used.Store(87)
	m.until(time.Minute, func() bool { disks, _ := m.latest(); return disks["/"] == 87 })
	if got := m.incidents("disk", "/", "open"); len(got) != 1 {
		t.Fatalf("disk changed state at 87%%: %+v", got)
	}
	disk.used.Store(84)
	m.until(time.Minute, func() bool { disks, _ := m.latest(); return disks["/"] == 84 })
	if got := m.incidents("disk", "/", "open"); len(got) != 1 {
		t.Fatalf("disk resolved on the first 84%% sample: %+v", got)
	}
	m.awaitIncident("disk", "/", "resolved", "")
	s.awaitMessages(2)
}

func TestS3_A5_ContainerLifecycle(t *testing.T) {
	s := newScenario(t)
	fake := hostmetricstest.StartDocker(t)
	fake.Set(map[string]string{"web": "running", "job": "running"})
	disk := new(diskUsage)
	disk.used.Store(45)
	m := s.metricsServer("docker-fixture", disk, fake.Path)
	wantHTTP(t, s.f.Dev.Do(http.MethodPost, s.base+"/alert-rules", map[string]any{
		"name": "Container fixture", "kind": "container_down", "target_type": "server",
		"target_id": m.path[strings.LastIndex(m.path, "/")+1:], "duration_s": 10,
	}), 201)
	m.awaitContainers(map[string]string{"web": "running", "job": "running"})
	fake.Set(map[string]string{"web": "exited", "job": "running"})
	m.awaitIncident("container_down", "web", "open", "exited")
	s.awaitMessages(1)
	fake.Set(map[string]string{"web": "running", "job": "running"})
	m.awaitIncident("container_down", "web", "resolved", "")
	s.awaitMessages(2)
	fake.Set(map[string]string{"web": "running"})
	m.awaitContainers(map[string]string{"web": "running"})
	if got := m.incidents("container_down", "job", ""); len(got) != 0 {
		t.Fatalf("removal alerted with docker_alert_removed off: %+v", got)
	}
	wantHTTP(t, s.f.Dev.Do(http.MethodPatch, m.path, map[string]bool{"docker_alert_removed": true}), 200)
	fake.Set(map[string]string{"web": "running", "job": "running"})
	m.awaitContainers(map[string]string{"web": "running", "job": "running"})
	fake.Set(map[string]string{"web": "running"})
	m.awaitIncident("container_down", "job", "open", "removed")
	s.awaitMessages(3)
	fake.Set(map[string]string{"web": "running", "sidecar": "running"})
	m.awaitContainers(map[string]string{"web": "running", "job": "missing", "sidecar": "running"})
	fake.Refuse()
	m.awaitIncident("container_down", "web", "open", "docker unavailable")
	m.awaitIncident("container_down", "sidecar", "open", "docker unavailable")
	s.awaitMessages(5)
}
