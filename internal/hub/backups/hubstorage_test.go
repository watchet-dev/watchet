package backups_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

// With hub storage off for its workspace, a server's backups stop: run now is refused, a scheduled slot records a
// failed run with the reason and alerts without reaching the agent, and no repository opens on hub storage; the
// dumps already there stay readable (S14-HST-2, S14-HST-3).
func TestS14_HST_2_S14_HST_3_HubStorageOffStopsBackupsThere(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app")
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	workspace := schedulerWorkspace(t, f)
	f.hub.Exec(t, "UPDATE workspaces SET allow_hub_storage=0 WHERE id=?", workspace)

	if _, _, err := m.service.RunNow(t.Context(), workspace, job, nil); !errors.Is(err, backups.ErrHubStorageOff) {
		t.Fatalf("run now with hub storage off: %v", err)
	}
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != "config" {
		t.Fatalf("config of the existing repository = %q", raw)
	}
	slot := f.hub.Clock().Now().Truncate(time.Hour)
	f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=?,schedule='0 * * * *',schedule_from_ms=? WHERE id=?`, slot.UnixMilli(), slot.UnixMilli(), job)
	f.hub.Clock().Advance(5 * time.Minute)
	for range 2 {
		if err := m.service.Schedule(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	runs := f.hub.Read(t, `SELECT status,error FROM backup_runs WHERE trigger='schedule' AND job_id=?`, job)
	if len(runs) != 1 || runs[0]["status"] != "failed" || !strings.Contains(runs[0]["error"].(string), "hub storage is off") {
		t.Fatalf("scheduled runs = %v", runs)
	}
	if reason := m.spy.reason("backup_failed"); !strings.Contains(reason, "hub storage is off") {
		t.Fatalf("backup_failed alert = %q", reason)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if frame, err := agent.Receive(ctx); err == nil {
		t.Fatalf("the agent got %+v", frame)
	}

	g := f
	g.server, g.token = f.hub.Enroll(t, f.hub.Read(t, "SELECT slug FROM workspaces WHERE id=?", workspace)[0]["slug"].(string))
	if body, _ := g.do(t, "POST", "?create=true", nil, http.StatusForbidden); !strings.Contains(string(body), "hub_storage_off") {
		t.Fatalf("a new repository on hub storage: %s", body)
	}
}

// With hub storage off, a workspace on its own bucket cannot propose the hub, a proposed change to the hub cannot be
// approved, and an approved one is cancelled when it would take effect (S14-HST-2).
func TestS14_HST_2_HubStorageOffRefusesTheHubTarget(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var own targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&own)
	f.approveAndApply(t, own.ID, false)
	hubOff := func(off bool) {
		value := 1
		if off {
			value = 0
		}
		f.hub.Exec(t, "UPDATE workspaces SET allow_hub_storage=? WHERE id=?", value, f.seed.W.ID)
	}

	hubOff(true)
	f.propose(t, map[string]any{"kind": "hub"}, http.StatusConflict, "hub_storage_off")
	hubOff(false)
	var back targetView
	f.propose(t, map[string]any{"kind": "hub"}, 201, "").Decode(&back)
	hubOff(true)
	path := "/api/watchet/hub/backups/targets/" + back.ID + "/approve"
	expectStatus(t, f.seed.Adm.Do("POST", path, nil, apptest.Confirm("backup.target_approve", back.ID)), http.StatusConflict, "hub_storage_off")
	hubOff(false)
	expectStatus(t, f.seed.Adm.Do("POST", path, nil, apptest.Confirm("backup.target_approve", back.ID)), 200, "")
	hubOff(true)
	f.hub.Clock().Advance(24*time.Hour + time.Second)
	runHousekeeping(t, f.hub, "backups_targets")
	if rows := f.hub.Read(t, "SELECT state FROM backup_targets WHERE id=?", back.ID); rows[0]["state"] != "cancelled" {
		t.Fatalf("the change to the hub = %v", rows)
	}
	if reason := f.m.spy.reason("backup_target_cancelled"); !strings.Contains(reason, "hub storage is off") {
		t.Fatalf("cancel notification = %q", reason)
	}
	if audit := f.hub.Read(t, "SELECT actor FROM audit_log WHERE action='backup_target.cancel' AND target_id=?", back.ID); len(audit) != 1 || audit[0]["actor"] != "system" {
		t.Fatalf("cancel audit = %v", audit)
	}
	var targets struct {
		Current, Pending *targetView
		HubStorage       bool `json:"hub_storage"`
	}
	expectStatus(t, f.seed.Obs.Do("GET", f.base+"/target", nil), 200, "").Decode(&targets)
	if targets.Current == nil || targets.Current.ID != own.ID || targets.Pending != nil || targets.HubStorage {
		t.Fatalf("targets = %+v", targets)
	}
}

// A server's first status, or a repository row left empty, opens no hub storage while it is off: nothing lands
// there, not even through the create request restic starts with (S14-HST-3). An initialized repository stays
// readable.
func TestS14_HST_3_AgentStatusOpensNoHubStorage(t *testing.T) {
	f, m := schedulerFixture(t)
	workspace := schedulerWorkspace(t, f)
	allow := func(on int) {
		f.hub.Exec(t, "UPDATE workspaces SET allow_hub_storage=? WHERE id=?", on, workspace)
	}
	refused := func() {
		t.Helper()
		for _, path := range []string{"?create=true", "config", "keys/" + nameOf("key"), "data/" + nameOf("dump")} {
			if body, _ := f.do(t, "POST", path, strings.NewReader(map[bool]string{true: "key", false: "dump"}[strings.HasPrefix(path, "keys")]), http.StatusForbidden); !strings.Contains(string(body), "hub_storage_off") {
				t.Fatalf("POST %s = %s", path, body)
			}
		}
	}
	allow(0)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app")
	if rows := f.hub.Read(t, "SELECT id FROM backup_repos"); len(rows) != 0 {
		t.Fatalf("the status report opened hub storage: %v", rows)
	}
	if rows := f.hub.Read(t, "SELECT name FROM backup_sources"); len(rows) != 1 {
		t.Fatalf("sources = %v", rows)
	}
	refused()
	allow(1)
	reportSources(t, f, agent, "app")
	allow(0)
	refused()
	allow(1)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	allow(0)
	f.do(t, "GET", "config", nil, 200)
}
