package backups_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	agentbackup "github.com/watchet-dev/watchet/internal/agent/backup"
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/proto"
)

type resticFixtureSnapshot struct {
	ID string    `json:"id"`
	At time.Time `json:"time"`
}

func resticFixtureSnapshots(t *testing.T, run func(...string) []byte) []resticFixtureSnapshot {
	t.Helper()
	var snapshots []resticFixtureSnapshot
	if err := json.Unmarshal(run("snapshots"), &snapshots); err != nil {
		t.Fatal(err)
	}
	return snapshots
}

func TestS5_A5_ResticRetentionAndTrashRestore(t *testing.T) {
	t.Parallel()
	f, m, repoID := housekeepingFixture(t, true)
	restic := fixtureRestic(t, f)
	run := func(args ...string) []byte { return restic(f.server, f.token, args...) }
	run("init")
	start := f.hub.Clock().Now().UTC().Truncate(24 * time.Hour).Add(3 * time.Hour)
	// Reserve the weekly slot through the fixture so only the manual window is tested.
	f.hub.Exec(t, "UPDATE backup_repos SET maint_slot_ms=? WHERE id=?", start.AddDate(0, 0, 40).UnixMilli(), repoID)
	file := filepath.Join(t.TempDir(), "fixture.sqlite")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), "CREATE TABLE fixture (day INTEGER)"); err != nil {
		t.Fatal(err)
	}
	for day := range 20 {
		now := start.AddDate(0, 0, day)
		f.hub.Clock().Set(now)
		if _, err := db.ExecContext(t.Context(), "INSERT INTO fixture VALUES (?)", day); err != nil {
			t.Fatal(err)
		}
		run("backup", "--time", now.Format("2006-01-02 15:04:05"), "--host", "fixture",
			"--tag", "watchet-src:fixture", file)
	}
	initial := resticFixtureSnapshots(t, run)
	if len(initial) != 20 {
		t.Fatalf("initial snapshots: %d", len(initial))
	}
	for day, item := range initial {
		if !item.At.Equal(start.AddDate(0, 0, day)) {
			t.Fatalf("snapshot day %d timestamp: %s", day, item.At)
		}
		f.do(t, "HEAD", "snapshots/"+item.ID, nil, 200)
	}
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "fixture")
	ws := schedulerWorkspace(t, f)
	job := f.hub.Read(t, "SELECT id FROM backup_jobs")[0]["id"].(string)
	if _, err := m.service.UpdateJob(t.Context(), ws, job, "cli", backups.JobPatch{Retention: &backups.Retention{Last: 1, Daily: 1}}); err != nil {
		t.Fatal(err)
	}
	if m.spy.count("backup_retention_lowered") != 1 {
		t.Fatal("retention reduction did not notify")
	}
	f.do(t, "DELETE", "snapshots/"+initial[0].ID, nil, 403)
	f.do(t, "DELETE", "snapshots/"+initial[0].ID, nil, 403)
	if m.spy.count("backup_unexpected_delete") != 1 {
		t.Fatal("the delete alert was not deduplicated")
	}
	f.hub.Clock().Advance(61 * time.Minute)
	f.do(t, "DELETE", "snapshots/"+initial[0].ID, nil, 403)
	if m.spy.count("backup_unexpected_delete") != 2 {
		t.Fatal("the next hour did not allow another alert")
	}
	agent.Disconnect()
	f.hub.Clock().Set(initial[6].At.AddDate(0, 0, 14).Add(-time.Minute))
	agent = connectPolicyAgent(t, f, &m.policyModule)
	command := startFixtureMaintenance(t, f, agent, repoID)
	f.do(t, "DELETE", "snapshots/"+initial[6].ID, nil, 403)
	f.hub.Clock().Advance(2 * time.Minute)
	f.do(t, "DELETE", "snapshots/"+initial[6].ID, nil, 200)
	if _, err := m.storage.RestoreTrash(t.Context(), f.server, ""); err != nil {
		t.Fatal(err)
	}
	flags := []string{"forget", "--tag", "watchet-src:fixture", "--group-by", "host", "--keep-last", "3", "--keep-daily", "7", "--keep-weekly", "4", "--keep-monthly", "6", "--keep-within", "15d"}
	var planned []struct{ Remove []resticFixtureSnapshot }
	if err := json.Unmarshal(run(append(flags, "--dry-run")...), &planned); err != nil {
		t.Fatal(err)
	}
	remove := make(map[string]bool)
	for _, group := range planned {
		for _, item := range group.Remove {
			if received := item.At; received.After(f.hub.Clock().Now().AddDate(0, 0, -14)) {
				t.Fatal("restic retention selected a protected snapshot")
			}
			remove[item.ID] = true
		}
	}
	if len(remove) == 0 {
		t.Fatal("fixture did not select expired snapshots")
	}
	maintain := fixtureMaintenanceRunner(t, f)
	if result := maintain(command, agent); !result.OK || result.CheckOK == nil || !*result.CheckOK {
		t.Fatalf("maintenance with original retention: %q", result.Error)
	}
	remaining := resticFixtureSnapshots(t, run)
	if len(remaining) != len(initial)-len(remove) {
		t.Fatalf("remaining snapshots: %d, removed %d", len(remaining), len(remove))
	}
	for _, item := range remaining {
		if remove[item.ID] {
			t.Fatal("snapshot selected for deletion remains live")
		}
	}
	if result, err := m.storage.RestoreTrash(t.Context(), f.server, ""); err != nil || result.Moved == 0 {
		t.Fatalf("restore trash: %+v %v", result, err)
	}
	if output := run("check"); strings.Contains(string(output), "Fatal:") {
		t.Fatal("restored repository did not pass restic check")
	}
	f.hub.Clock().Advance(7 * 24 * time.Hour)
	if err := m.service.ApplyPendingRetention(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := f.hub.Read(t, "SELECT retention_pending FROM backup_jobs WHERE id=?", job); got[0]["retention_pending"] != nil {
		t.Fatal("pending retention was not applied")
	}
	if len(f.hub.Read(t, "SELECT id FROM audit_log WHERE action='backup_job.retention_applied' AND target_id=?", job)) != 1 {
		t.Fatal("missing retention application audit")
	}
	agent.Disconnect()
	agent = connectPolicyAgent(t, f, &m.policyModule)
	command = startFixtureMaintenance(t, f, agent, repoID)
	var frame proto.Command
	var args agentbackup.MaintainArgs
	if json.Unmarshal(command.Data, &frame) != nil || json.Unmarshal(frame.Args, &args) != nil || len(args.Policies) != 1 ||
		args.KeepWithinDays != 15 || args.Policies[0].Keep != (agentbackup.Keep{Last: 3, Daily: 1}) {
		t.Fatalf("maintenance args did not use applied retention and the floor: %+v", args)
	}
	if result := maintain(command, agent); !result.OK || result.Forgotten == 0 {
		t.Fatalf("maintenance with applied retention: removed %d, error %q", result.Forgotten, result.Error)
	}
	kept := make(map[string]bool)
	for _, item := range resticFixtureSnapshots(t, run) {
		kept[item.ID] = true
	}
	for i, item := range initial {
		if (i >= len(initial)-3 || item.At.After(f.hub.Clock().Now().AddDate(0, 0, -14))) && !kept[item.ID] {
			t.Fatalf("maintenance removed protected snapshot %d", i)
		}
	}
}

func TestS5_A5_ResticBrakeAndArchivedRecovery(t *testing.T) {
	t.Parallel()
	f, m, repoID := housekeepingFixtureWithFloor(t, false, 1)
	restic := fixtureRestic(t, f)
	run := func(args ...string) []byte { return restic(f.server, f.token, args...) }
	run("init")
	start := f.hub.Clock().Now().UTC().Truncate(24 * time.Hour).Add(3 * time.Hour)
	f.hub.Exec(t, "UPDATE backup_repos SET maint_slot_ms=? WHERE id=?", start.AddDate(0, 0, 20).UnixMilli(), repoID)
	file := filepath.Join(t.TempDir(), "fixture.bin")
	for day := range 10 {
		now := start.AddDate(0, 0, day)
		f.hub.Clock().Set(now)
		writeResticFixture(t, file, 20<<20)
		run("backup", "--time", now.Format("2006-01-02 15:04:05"), "--host", "fixture", "--tag", "watchet-src:fixture", file)
	}
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "fixture")
	f.hub.Exec(t, `UPDATE backup_jobs SET retention='{"last":1,"daily":0,"weekly":0,"monthly":0}'`)
	maintain := fixtureMaintenanceRunner(t, f)
	result := maintain(startFixtureMaintenance(t, f, agent, repoID), agent)
	incidents := f.hub.Read(t, "SELECT id,state FROM incidents WHERE source_id=? AND kind='backup_maintenance_failed'", repoID)
	brake := f.hub.Read(t, "SELECT id FROM incidents WHERE source_id=? AND kind='backup_mass_delete'", repoID)
	if result.OK || !strings.Contains(result.Error, "deletes refused by hub") || len(brake) != 1 || len(incidents) != 1 || incidents[0]["state"] != "open" {
		t.Fatalf("cleanup should hit the brake and open one incident, got error %q, mass-delete events %d, maintenance incidents %v, log %q", result.Error, len(brake), incidents, result.LogTail)
	}
	developer := f.hub.Login("dev@test.local", apptest.Password)
	base := "/api/watchet/w/matrix-w"
	repo := base + "/backups/repos/" + repoID
	if res := developer.Do("POST", repo+"/allow-large-cleanup", nil, apptest.Confirm("backup.allow_large_cleanup", repoID)); res.Status() != 200 {
		t.Fatalf("allow large cleanup: HTTP %d %s", res.Status(), res.Code())
	}
	agent.Disconnect()
	f.hub.Clock().Advance(10 * time.Minute)
	agent = connectPolicyAgent(t, f, &m.policyModule)
	if result := maintain(startFixtureMaintenance(t, f, agent, repoID), agent); !result.OK || result.CheckOK == nil || !*result.CheckOK {
		t.Fatalf("maintenance after allowing cleanup: %q", result.Error)
	}
	if got := f.hub.Read(t, "SELECT state FROM incidents WHERE id=?", incidents[0]["id"]); got[0]["state"] != "resolved" {
		t.Fatal("maintenance incident stayed open after successful cleanup")
	}
	remaining := resticFixtureSnapshots(t, run)
	if len(remaining) != 3 {
		t.Fatalf("expected 3 retained snapshots, got %d", len(remaining))
	}
	job := f.hub.Read(t, "SELECT id FROM backup_jobs")[0]["id"]
	for _, item := range remaining {
		f.hub.Exec(t, `INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,job_id,file_name,time_ms,received_ms,size_bytes)
VALUES (?,?,?,'fixture',?,'fixture.bin',?,?,?)`, repoID, item.ID, item.ID[:8], job, item.At.UnixMilli(), item.At.UnixMilli(), 20<<20)
	}
	read := func() backups.SessionReadToken {
		t.Helper()
		res := developer.Do("POST", repo+"/read-token", nil, apptest.Confirm("backup.read_access", repoID))
		if res.Status() != 201 {
			t.Fatalf("issue read token: HTTP %d %s", res.Status(), res.Code())
		}
		var token backups.SessionReadToken
		res.Decode(&token)
		return token
	}
	issued := read()
	if res := developer.Do("DELETE", base+"/servers/"+f.server, nil, apptest.Confirm("server.delete", f.server)); res.Status() != 204 {
		t.Fatalf("archive repository via server deletion: HTTP %d %s", res.Status(), res.Code())
	}
	if got := f.hub.Read(t, "SELECT archived_reason FROM backup_repos WHERE id=?", repoID); got[0]["archived_reason"] != "server_deleted" {
		t.Fatal("repository was not archived")
	}
	if got := f.hub.Read(t, "SELECT snapshot_id FROM backup_snapshots WHERE repo_id=? AND present=1", repoID); len(got) != len(remaining) {
		t.Fatalf("archive retained %d snapshot rows, want %d", len(got), len(remaining))
	}
	for _, token := range []backups.SessionReadToken{issued, read()} {
		archived := resticFixtureSnapshots(t, func(args ...string) []byte {
			return restic(token.Username, token.Token, append([]string{"--no-lock"}, args...)...)
		})
		if len(archived) != len(remaining) || archived[len(archived)-1].ID != remaining[len(remaining)-1].ID {
			t.Fatal("archive does not expose the retained repository files")
		}
	}
	restic(issued.Username, issued.Token, "--no-lock", "check", "--read-data")
}

func writeResticFixture(t *testing.T, path string, size int64) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := io.CopyN(file, rand.Reader, size)
	if err := file.Close(); err != nil || writeErr != nil {
		t.Fatalf("write restic fixture: %v, %v", writeErr, err)
	}
}

func startFixtureMaintenance(t *testing.T, f storageFixture, agent *gatewaytest.Agent, repoID string) proto.Envelope {
	t.Helper()
	developer := f.hub.Login("dev@test.local", apptest.Password)
	res := developer.Do("POST", "/api/watchet/w/matrix-w/backups/repos/"+repoID+"/maintain", nil)
	if res.Status() != 202 {
		t.Fatalf("start maintenance: HTTP %d %s", res.Status(), res.Code())
	}
	var reply struct {
		ID string `json:"command_id"`
	}
	res.Decode(&reply)
	// A guard against hangs, not a speed limit: tests with restic run side by side.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	frame, err := agent.Receive(ctx)
	if err != nil || frame.ID != reply.ID {
		t.Fatalf("maintenance dispatch: %v", err)
	}
	waitPolicy(t, func() bool {
		return f.hub.Read(t, "SELECT window_open_ms FROM backup_repos WHERE id=?", repoID)[0]["window_open_ms"] != nil
	})
	return frame
}

func fixtureMaintenanceRunner(t *testing.T, f storageFixture) func(proto.Envelope, *gatewaytest.Agent) agentbackup.MaintainResult {
	t.Helper()
	binary, cert := fixtureResticPaths(t, f)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secrets", "restic.pw"), []byte("fixture-repository-password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(dir, "restic")
	writeExecutable(t, wrapper, `exec `+strconv.Quote(binary)+` --cacert `+strconv.Quote(cert)+` "$@"`)
	c := clock.Real()
	engine := agentbackup.New(agentbackup.Options{
		Restic: wrapper, Etc: dir, Cache: filepath.Join(dir, "cache"),
		Search: os.Getenv("PATH"), HubSocket: f.url(), AgentToken: f.token, ServerID: func() string { return f.server }, Clock: c,
	})
	var modules module.Registry
	var commands agentcmd.Registry
	if err := engine.Register(&modules, &commands); err != nil {
		t.Fatal(err)
	}
	modules.Apply([]byte(`{"backup":{"repo_url":` + strconv.Quote(f.url()) + `}}`))
	if err := modules.Start(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	out := &backupAgentOutput{Client: &conn.Client{Clock: f.hub.Clock()}, results: make(chan proto.Envelope, 1)}
	runner, err := agentcmd.Open(t.Context(), dir, c, &commands, out)
	if err != nil {
		t.Fatal(err)
	}
	return func(command proto.Envelope, agent *gatewaytest.Agent) agentbackup.MaintainResult {
		t.Helper()
		runner.Handle(command)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		var frame proto.Envelope
		select {
		case frame = <-out.results:
		case <-ctx.Done():
			t.Fatal("maintenance result timed out")
		}
		var result proto.CommandResult
		var maintain agentbackup.MaintainResult
		if err := json.Unmarshal(frame.Data, &result); err != nil || !result.OK || json.Unmarshal(result.Result, &maintain) != nil {
			t.Fatalf("invalid maintenance result: %v", err)
		}
		if err := agent.Send(ctx, frame); err != nil {
			t.Fatal(err)
		}
		if ack, err := agent.Receive(ctx); err != nil || ack.Type != "ack" || ack.Re == nil || *ack.Re != frame.ID {
			t.Fatalf("maintenance acknowledgement: %v %v", ack.Type, err)
		}
		return maintain
	}
}

// A repository of a workspace at its storage limit can still clean itself: restic writes its locks, new indexes and
// repacked data in a maintenance window before it deletes what they replace (S5-BUD-7). Backups stay refused.
func TestS5_BUD_7_ResticCleansAFullRepository(t *testing.T) {
	t.Parallel()
	f, m, repoID := housekeepingFixtureWithFloor(t, false, 1)
	restic := fixtureRestic(t, f)
	run := func(args ...string) []byte { return restic(f.server, f.token, args...) }
	run("init")
	start := f.hub.Clock().Now().UTC().Truncate(24 * time.Hour).Add(3 * time.Hour)
	f.hub.Exec(t, "UPDATE backup_repos SET maint_slot_ms=? WHERE id=?", start.AddDate(0, 0, 20).UnixMilli(), repoID)
	dir := t.TempDir()
	file, small := filepath.Join(dir, "fixture.bin"), filepath.Join(dir, "small.bin")
	writeResticFixture(t, file, 150<<20)
	for day := range 8 {
		now := start.AddDate(0, 0, day)
		f.hub.Clock().Set(now)
		writeResticFixture(t, small, 3<<20)
		run("backup", "--time", now.Format("2006-01-02 15:04:05"), "--host", "fixture", "--tag", "watchet-src:fixture", file, small)
	}
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "fixture")
	f.hub.Exec(t, `UPDATE backup_jobs SET retention='{"last":1,"daily":0,"weekly":0,"monthly":0}'`)
	f.hub.Exec(t, "UPDATE workspaces SET limit_backup_gb=1")
	// Trash of an earlier cleanup fills the workspace to its limit.
	runHousekeeping(t, f.hub, "backups_flush")
	used := f.hub.Read(t, "SELECT used_bytes FROM backup_repos WHERE id=?", repoID)
	trash := filepath.Join(f.root, "restic-trash", f.server, f.hub.Clock().Now().UTC().Format("2006-01-02"), "data", nameOf("deleted"))
	if err := os.MkdirAll(filepath.Dir(trash), 0o700); err != nil {
		t.Fatal(err)
	}
	writeResticFixture(t, trash, 0)
	if err := os.Truncate(trash, 1<<30-used[0]["used_bytes"].(int64)); err != nil {
		t.Fatal(err)
	}
	if err := m.storage.RescanStorage(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.do(t, "POST", "data/"+nameOf("dump"), strings.NewReader("dump"), 507)
	result := fixtureMaintenanceRunner(t, f)(startFixtureMaintenance(t, f, agent, repoID), agent)
	runHousekeeping(t, f.hub, "backups_flush")
	if !result.OK || result.CheckOK == nil || !*result.CheckOK {
		t.Fatalf("maintenance at the storage limit: %q, log %q", result.Error, result.LogTail)
	}
	row := f.hub.Read(t, "SELECT used_bytes,trash_bytes FROM backup_repos WHERE id=?", repoID)[0]
	if over := row["used_bytes"].(int64) + row["trash_bytes"].(int64) - 1<<30; over > 128<<20 {
		t.Fatalf("cleanup went %d bytes over the limit", over)
	}
	if remaining := resticFixtureSnapshots(t, run); len(remaining) != 3 {
		t.Fatalf("expected 3 retained snapshots, got %d", len(remaining))
	}
}
