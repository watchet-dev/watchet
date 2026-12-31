package backups_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/proto"
)

var raisedRetention = backups.Retention{Last: 30, Daily: 60, Weekly: 52, Monthly: 24}

// nextSunday moves the clock to a minute after the next weekly maintenance slot.
func nextSunday(f storageFixture) {
	now := f.hub.Clock().Now().UTC()
	slot := time.Date(now.Year(), now.Month(), now.Day(), 4, 0, 0, 0, time.UTC)
	for slot.Weekday() != time.Sunday || !slot.After(now) {
		slot = slot.AddDate(0, 0, 1)
	}
	f.hub.Clock().Set(slot.Add(time.Minute))
}

// receivedPolicies reads frames until the maintenance command and returns its retention and id.
func receivedPolicies(t *testing.T, agent *gatewaytest.Agent) (id string, keep backups.Retention) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		frame, err := agent.Receive(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var command proto.Command
		if frame.Type != "command" || json.Unmarshal(frame.Data, &command) != nil || command.Name != maintenanceCommand {
			continue
		}
		var args struct {
			Policies []struct{ Keep backups.Retention }
		}
		if err := json.Unmarshal(command.Args, &args); err != nil || len(args.Policies) != 1 {
			t.Fatalf("maintenance arguments %s: %v", command.Args, err)
		}
		return frame.ID, args.Policies[0].Keep
	}
}

func TestS5_RET_2_RaisedRetentionReachesAWaitingMaintenance(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "db")
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	workspace := schedulerWorkspace(t, f)
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	agent.Disconnect()
	waitPolicy(t, func() bool { return !m.app.Gateway.Connected(f.server) })
	nextSunday(f)
	if err := m.service.ScheduleMaintenance(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rows := f.hub.Read(t, `SELECT state FROM agent_commands WHERE name=?`, maintenanceCommand); len(rows) != 1 || rows[0]["state"] != "pending" {
		t.Fatalf("waiting maintenance: %v", rows)
	}
	if _, err := m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Retention: &raisedRetention}); err != nil {
		t.Fatal(err)
	}
	if _, keep := receivedPolicies(t, connectPolicyAgent(t, f, &m.policyModule)); keep != raisedRetention {
		t.Fatalf("delivered retention %+v", keep)
	}
}

// A maintenance that the agent already has carries the old retention: the hub refuses its snapshot deletes without an
// alarm about an unexpected delete, and the next maintenance deletes by the new retention.
func TestS5_RET_2_RaisedRetentionStopsASentMaintenance(t *testing.T) {
	f, m := schedulerFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	old, index := nameOf("old"), nameOf("index")
	f.do(t, "POST", "snapshots/"+old, strings.NewReader("old"), 200)
	f.do(t, "POST", "index/"+index, strings.NewReader("index"), 200)
	f.hub.Clock().Advance(15 * 24 * time.Hour)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "db")
	workspace := schedulerWorkspace(t, f)
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	repo := f.hub.Read(t, `SELECT id FROM backup_repos`)[0]["id"].(string)
	if _, _, err := m.service.MaintainNow(t.Context(), workspace, repo, nil); err != nil {
		t.Fatal(err)
	}
	command, _ := receivedPolicies(t, agent)
	if _, err := m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Retention: &raisedRetention}); err != nil {
		t.Fatal(err)
	}
	f.do(t, "DELETE", "snapshots/"+old, nil, 403)
	f.do(t, "DELETE", "index/"+index, nil, 200)
	f.do(t, "HEAD", "snapshots/"+old, nil, 200)
	if m.spy.count("backup_unexpected_delete") != 0 || m.spy.count("backup_mass_delete") != 0 {
		t.Fatal("the hub raised an alarm about its own maintenance")
	}
	sendBackupResult(t, f, agent, command, maintenanceCommand, map[string]any{"ok": false, "error": "forget: deletes refused by hub"})
	waitPolicy(t, func() bool { return m.spy.count("backup_maintenance_failed") == 1 })
	if reason := m.spy.reason("backup_maintenance_failed"); !strings.Contains(reason, "the retention was raised while it ran") {
		t.Fatalf("maintenance reason %q", reason)
	}
	f.hub.Clock().Advance(11 * time.Minute)
	if _, _, err := m.service.MaintainNow(t.Context(), workspace, repo, nil); err != nil {
		t.Fatal(err)
	}
	if _, keep := receivedPolicies(t, agent); keep != raisedRetention {
		t.Fatalf("next maintenance: %+v", keep)
	}
	f.do(t, "DELETE", "snapshots/"+old, nil, 200)
}

func TestS5_SCH_5_RareSchedulesAreChecked(t *testing.T) {
	for name, test := range map[string]struct {
		schedule string
		// from is when the job was enabled, before its slot at, whose grace ends at due.
		from, at, due time.Time
	}{
		"monthly": {
			"0 3 1 * *", time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 1, 3, 0, 0, 0, time.UTC),
			time.Date(2026, 2, 15, 3, 0, 0, 0, time.UTC),
		},
		"quarterly": {
			"0 3 1 */3 *", time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 1, 3, 0, 0, 0, time.UTC),
			time.Date(2026, 5, 16, 15, 0, 0, 0, time.UTC),
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, m := schedulerFixture(t)
			agent := connectPolicyAgent(t, f, &m.policyModule)
			reportSources(t, f, agent, "db")
			agent.Disconnect()
			job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
			from := test.from.UnixMilli()
			f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=?,schedule=?,schedule_from_ms=?,missed_checked_ms=? WHERE id=?`,
				from, test.schedule, from, from, job)
			missed := func(at time.Time) int {
				t.Helper()
				f.hub.Clock().Set(at)
				before := m.spy.count("backup_missed")
				if err := m.service.CheckMissed(t.Context()); err != nil {
					t.Fatal(err)
				}
				return m.spy.count("backup_missed") - before
			}
			if n := missed(test.due.Add(-time.Minute)); n != 0 {
				t.Fatalf("%d alerts before the grace ended", n)
			}
			// The run of the slot is pruned, the job remembers its success.
			f.hub.Exec(t, `UPDATE backup_jobs SET last_success_ms=? WHERE id=?`, test.at.Add(time.Hour).UnixMilli(), job)
			missed(test.due.Add(time.Minute))
			if n := m.spy.count("backup_missed"); n != 0 {
				t.Fatalf("%d alerts for a slot whose run was pruned", n)
			}
			f.hub.Exec(t, `UPDATE backup_jobs SET last_success_ms=NULL,missed_checked_ms=? WHERE id=?`, from, job)
			// The hub's own job may be first to find it.
			missed(test.due.Add(5 * time.Minute))
			row := f.hub.Read(t, `SELECT missed_since_ms FROM backup_jobs WHERE id=?`, job)[0]
			if m.spy.count("backup_missed") != 1 || row["missed_since_ms"] != test.at.UnixMilli() {
				t.Fatalf("alerts %d, missed since %v, want %d", m.spy.count("backup_missed"), row["missed_since_ms"], test.at.UnixMilli())
			}
			if n := missed(test.due.Add(10 * time.Minute)); n != 0 {
				t.Fatalf("the same slot was reported again: %d", n)
			}
		})
	}
}

// Nothing would close the alert of a job that makes no more runs (S5-RES-2).
func TestS5_RES_2_FailureOfADisabledJobOpensNoAlert(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "db")
	workspace := schedulerWorkspace(t, f)
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	fail := func() {
		t.Helper()
		run, _, err := m.service.RunNow(t.Context(), workspace, job, nil)
		if err != nil {
			t.Fatal(err)
		}
		enabled := f.hub.Read(t, `SELECT enabled FROM backup_jobs`)[0]["enabled"] != int64(0)
		if enabled {
			off := false
			if _, err := m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Enabled: &off}); err != nil {
				t.Fatal(err)
			}
		}
		if frame, err := agent.Receive(t.Context()); err != nil || frame.ID != run.CommandID {
			t.Fatalf("run command: %+v %v", frame, err)
		}
		sendBackupResult(t, f, agent, run.CommandID, "backup.run", map[string]any{"ok": false, "error": "pg_dump failed", "duration_ms": 1})
		got, err := backups.ReadRun(t.Context(), m.app.DB.Reader(), workspace, run.ID)
		if err != nil || got.Status != "failed" || got.Error != "pg_dump failed" {
			t.Fatalf("failed run: %+v %v", got, err)
		}
	}
	on := true
	if _, err := m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	fail() // disabled while it ran
	fail() // started by hand on the disabled job
	if n := m.spy.count("backup_failed"); n != 0 {
		t.Fatalf("%d alerts on a disabled job", n)
	}
}
