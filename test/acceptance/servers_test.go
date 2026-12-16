//go:build itest

package acceptance

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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
