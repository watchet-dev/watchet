//go:build itest

package acceptance

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	alertapi "github.com/watchet-dev/watchet/internal/hub/alerting/api"
	"github.com/watchet-dev/watchet/test/hostmetricstest"
)

func TestS3_A1_S3_3_ConnectAndFirstAck(t *testing.T) {
	t.Parallel()
	a := metricsAcceptance(t)
	path, code := a.createServer(t, "pi-home", false)
	fixture := newMetricsFixture(t)
	agent := a.startMetricsAgent(t, code, fixture, "")
	agentHub{t, a.h, a.admin, a.base}.awaitConnected(path, agent)
	awaitAgentCondition(t, time.Until(agent.started.Add(20*time.Second)), agent, "first metrics ack", func() bool {
		return strings.Contains(string(mustRead(t, agent.logFile)), "first metrics ack")
	})
	t.Logf("first metrics ack observed at %s", time.Since(agent.started))
	awaitAgentCondition(t, time.Until(agent.started.Add(60*time.Second)), agent, "online sample with CPU, memory and root disk", func() bool {
		latest := a.latest(t, path)
		return latest.Status == "online" && latest.Sample != nil && latest.Sample.CPU != nil && latest.Sample.Mem.Pct != nil &&
			len(latest.Disks) == 1 && latest.Disks[0].Mount == "/"
	})
	requireNoListener(t, agent.process.Pid)
}

func TestS3_A3_DiskHysteresis(t *testing.T) {
	t.Parallel()
	a := metricsAcceptance(t)
	path, code := a.createServer(t, "disk-fixture", false)
	fixture := newMetricsFixture(t)
	fixture.disk(t, 91)
	agent := a.startMetricsAgent(t, code, fixture, "")
	a.awaitIncident(t, path, agent, "disk", "/", "open", "", 25*time.Second)
	a.bot.await(t, time.Until(agent.started.Add(20*time.Second)))
	fixture.disk(t, 87)
	a.awaitDisk(t, path, agent, 87)
	if got := a.findIncidents(t, path, "disk", "/", "open"); len(got) != 1 {
		t.Fatalf("disk changed state at 87%%: %+v", got)
	}
	a.bot.quiet(t, time.Second)
	fixture.disk(t, 84)
	a.awaitDisk(t, path, agent, 84)
	if got := a.findIncidents(t, path, "disk", "/", "open"); len(got) != 1 {
		t.Fatalf("disk resolved on the first 84%% sample: %+v", got)
	}
	a.awaitIncident(t, path, agent, "disk", "/", "resolved", "", 32*time.Second)
	a.bot.await(t, 5*time.Second)
}

func TestS3_A5_ContainerLifecycle(t *testing.T) {
	t.Parallel()
	a := metricsAcceptance(t)
	path, code := a.createServer(t, "docker-fixture", true)
	serverID := filepath.Base(path)
	a.h.Do(a.admin, http.MethodPost, a.base+"/alert-rules", map[string]any{
		"name": "Container fixture", "kind": "container_down", "target_type": "server", "target_id": serverID, "duration_s": 10,
	}).Want(t, 201, "")
	fixture := newMetricsFixture(t)
	docker := hostmetricstest.StartDocker(t)
	docker.Set(map[string]string{"web": "running", "job": "running"})
	agent := a.startMetricsAgent(t, code, fixture, docker.Path)
	a.awaitContainers(t, path, agent, map[string]string{"web": "running", "job": "running"})
	docker.Set(map[string]string{"web": "exited", "job": "running"})
	a.awaitIncident(t, path, agent, "container_down", "web", "open", "exited", 35*time.Second)
	a.bot.await(t, 5*time.Second)
	docker.Set(map[string]string{"web": "running", "job": "running"})
	a.awaitIncident(t, path, agent, "container_down", "web", "resolved", "", 32*time.Second)
	a.bot.await(t, 5*time.Second)
	docker.Set(map[string]string{"web": "running"})
	a.awaitContainers(t, path, agent, map[string]string{"web": "running"})
	if got := a.findIncidents(t, path, "container_down", "job", ""); len(got) != 0 {
		t.Fatalf("removal alerted with docker_alert_removed off: %+v", got)
	}
	a.h.Do(a.admin, http.MethodPatch, path, map[string]bool{"docker_alert_removed": true}).Want(t, 200, "")
	docker.Set(map[string]string{"web": "running", "job": "running"})
	a.awaitContainers(t, path, agent, map[string]string{"web": "running", "job": "running"})
	docker.Set(map[string]string{"web": "running"})
	a.awaitIncident(t, path, agent, "container_down", "job", "open", "removed", 35*time.Second)
	a.bot.await(t, 5*time.Second)
	docker.Set(map[string]string{"web": "running", "sidecar": "running"})
	a.awaitContainers(t, path, agent, map[string]string{"web": "running", "job": "missing", "sidecar": "running"})
	docker.Refuse()
	a.awaitIncident(t, path, agent, "container_down", "web", "open", "docker unavailable", 35*time.Second)
	a.awaitIncident(t, path, agent, "container_down", "sidecar", "open", "docker unavailable", 5*time.Second)
	a.bot.await(t, 5*time.Second)
	a.bot.await(t, 5*time.Second)
}

func (a alertHub) findIncidents(t *testing.T, path, kind, detail, state string) []alertapi.Incident {
	t.Helper()
	var page struct{ Items []alertapi.Incident }
	a.h.Do(a.admin, http.MethodGet, a.base+"/incidents?source_type=server&source_id="+filepath.Base(path), nil).Want(t, 200, "").Decode(t, &page)
	var found []alertapi.Incident
	for _, item := range page.Items {
		if item.Kind == kind && item.DetailID == detail && (state == "" || item.State == state) {
			found = append(found, item)
		}
	}
	return found
}

func requireNoListener(t *testing.T, pid int) {
	t.Helper()
	base := filepath.Join("/proc", strconv.Itoa(pid))
	fds, err := os.ReadDir(filepath.Join(base, "fd"))
	if err != nil {
		t.Fatal(err)
	}
	inodes := make(map[string]bool)
	for _, fd := range fds {
		target, err := os.Readlink(filepath.Join(base, "fd", fd.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if inode, ok := strings.CutPrefix(target, "socket:["); ok {
			inodes[strings.TrimSuffix(inode, "]")] = true
		}
	}
	for _, file := range []string{"tcp", "tcp6"} {
		raw, err := os.ReadFile(filepath.Join(base, "net", file))
		if file == "tcp6" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(raw), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) > 9 && fields[3] == "0A" && inodes[fields[9]] {
				t.Errorf("agent owns a TCP listener, inode %s", fields[9])
			}
		}
	}
}
