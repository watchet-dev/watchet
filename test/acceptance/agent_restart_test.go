//go:build itest

package acceptance

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/servers"
)

type fixtureCommand struct {
	Name         string `json:"name"`
	Args         any    `json:"args"`
	Redeliver    bool   `json:"redeliver"`
	UntilMS      int64  `json:"until_ms,omitempty"`
	HoldDelivery bool   `json:"hold_delivery,omitempty"`
}

func (a agentHub) dispatch(path string, body fixtureCommand) string {
	a.t.Helper()
	var command struct{ ID string }
	a.hub.Do(a.admin, http.MethodPost, path+"/test-commands", body).Want(a.t, 201, "").Decode(a.t, &command)
	if command.ID == "" {
		a.t.Fatal("test dispatch returned no command ID")
	}
	return command.ID
}

func (a agentHub) commands(path string) map[string]servers.Command {
	a.t.Helper()
	var page struct{ Items []servers.Command }
	a.hub.Do(a.admin, http.MethodGet, path+"/commands", nil).Want(a.t, 200, "").Decode(a.t, &page)
	items := make(map[string]servers.Command, len(page.Items))
	for _, command := range page.Items {
		items[command.ID] = command
	}
	return items
}

func stopTestAgent(t *testing.T, p agentProcess, signal os.Signal) {
	t.Helper()
	if err := p.process.Signal(signal); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("agent did not stop")
	}
}

func spoolContains(t *testing.T, p agentProcess, commandID string) bool {
	t.Helper()
	dir := filepath.Join(p.dataDir, "spool")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(commandID)) && bytes.Contains(data, []byte("command_result")) {
			return true
		}
	}
	return false
}

func TestS1_A11_AgentCrashAndResultReplay(t *testing.T) {
	a := startAgentHub(t, "watchet-agenttest")
	issue, _ := a.create()
	agent, _ := a.enroll(issue.Code)
	path := a.base + "/servers/" + agent.ServerID
	dir := t.TempDir()
	start := func() agentProcess {
		return startTestAgent(t, dir, "WATCHET_HUB_URL="+agent.HubURL, "WATCHET_AGENT_TOKEN="+agent.Token)
	}
	p := start()
	a.awaitConnected(path, p)
	marker := filepath.Join(dir, "once")
	once := a.dispatch(path, fixtureCommand{Name: "test.once", Args: map[string]string{"file": marker}, Redeliver: true})
	awaitAgentCondition(t, 5*time.Second, p, "test.once marker and acknowledgment", func() bool {
		data, err := os.ReadFile(marker)
		return err == nil && string(data) == "started\n" && a.commands(path)[once].State == "acked"
	})
	stopTestAgent(t, p, os.Kill)
	p = start()
	awaitAgentCondition(t, 5*time.Second, p, "agent restart result", func() bool {
		return a.commands(path)[once].State == "failed"
	})
	if a.commands(path)[once].Error != "internal: interrupted by agent restart" || string(mustRead(t, marker)) != "started\n" {
		t.Fatal("test.once did not record one interrupted run")
	}

	sleep := a.dispatch(path, fixtureCommand{Name: "test.sleep", Args: map[string]int{"s": 3}})
	awaitAgentCondition(t, 2*time.Second, p, "test.sleep acknowledgment", func() bool {
		return a.commands(path)[sleep].State == "acked"
	})
	a.hub.Kill()
	awaitAgentCondition(t, 6*time.Second, p, "spooled result while hub is offline", func() bool {
		return spoolContains(t, p, sleep)
	})
	a.hub.StartReady(3 * time.Second)
	awaitAgentCondition(t, 15*time.Second, p, "replayed result commit and acknowledgment", func() bool {
		items := a.commands(path)
		if len(items) != 2 || items[sleep].State != "done" {
			return false
		}
		entries, err := os.ReadDir(filepath.Join(dir, "spool"))
		if err != nil {
			t.Fatal(err)
		}
		return len(entries) == 0
	})
}

func TestS1_A12_HubRestartResumesCommands(t *testing.T) {
	a := startAgentHub(t, "watchet-agenttest")
	issue, _ := a.create()
	agent, _ := a.enroll(issue.Code)
	path := a.base + "/servers/" + agent.ServerID
	request := fixtureCommand{Name: "test.sleep", Args: map[string]int{"s": 1}, Redeliver: true}
	resume := a.dispatch(path, request)
	request.UntilMS = time.Now().Add(5 * time.Second).UnixMilli()
	expired := a.dispatch(path, request)
	if items := a.commands(path); items[resume].State != "pending" || items[expired].State != "pending" {
		t.Fatal("offline redeliver commands were not queued")
	}
	a.hub.Kill()
	a.hub.StartReady(3 * time.Second)
	select {
	case <-time.After(10 * time.Second):
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	p := startTestAgent(t, t.TempDir(), "WATCHET_HUB_URL="+agent.HubURL, "WATCHET_AGENT_TOKEN="+agent.Token)
	a.awaitConnected(path, p)
	awaitAgentCondition(t, 5*time.Second, p, "redelivery and expiration", func() bool {
		items := a.commands(path)
		return items[resume].State == "done" && items[expired].State == "failed" && items[expired].Error == "agent offline"
	})
	request.Redeliver, request.UntilMS, request.HoldDelivery = false, 0, true
	pending := a.dispatch(path, request)
	if a.commands(path)[pending].State != "pending" {
		t.Fatal("non-redeliver command is not pending at the crash boundary")
	}
	a.hub.Kill()
	a.hub.StartReady(3 * time.Second)
	items := a.commands(path)
	if len(items) != 3 || items[pending].State != "failed" || items[pending].Error != "hub restarted" {
		t.Fatal("hub restart did not fail the undelivered command")
	}
}
