package backups_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/watchet-dev/watchet/internal/hub/backups"
)

func TestS5_A5_ResticRetentionAndTrashRestore(t *testing.T) {
	f, m, repoID := housekeepingFixture(t, true)
	restic := fixtureRestic(t, f)
	run := func(args ...string) []byte { return restic(f.server, f.token, args...) }
	run("init")
	start := f.hub.Clock().Now().UTC().Truncate(24 * time.Hour).Add(3 * time.Hour)
	// Reserve the weekly slot through the fixture so only the manual window is tested.
	f.hub.Exec(t, "UPDATE backup_repos SET maint_slot_ms=? WHERE id=?", start.AddDate(0, 0, 20).UnixMilli(), repoID)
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
	type snapshot struct {
		ID string    `json:"id"`
		At time.Time `json:"time"`
	}
	var initial []snapshot
	if err := json.Unmarshal(run("snapshots"), &initial); err != nil || len(initial) != 20 {
		t.Fatalf("initial snapshots: %d %v", len(initial), err)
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
	repo, _, err := m.service.MaintainNow(t.Context(), ws, repoID, nil)
	if err != nil || repo.MaintCommandID == nil {
		t.Fatalf("maintenance: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if frame, err := agent.Receive(ctx); err != nil || frame.ID != *repo.MaintCommandID {
		t.Fatalf("maintenance dispatch: %v", err)
	}
	waitPolicy(t, func() bool {
		rows := f.hub.Read(t, "SELECT window_open_ms FROM backup_repos WHERE id=?", repoID)
		return rows[0]["window_open_ms"] != nil
	})
	f.do(t, "DELETE", "snapshots/"+initial[len(initial)-1].ID, nil, 403)
	f.do(t, "DELETE", "snapshots/"+initial[0].ID, nil, 200)
	if _, err := m.storage.RestoreTrash(t.Context(), f.server, ""); err != nil {
		t.Fatal(err)
	}
	flags := []string{"forget", "--tag", "watchet-src:fixture", "--keep-last", "3", "--keep-daily", "7", "--keep-weekly", "4", "--keep-monthly", "6", "--keep-within", "15d"}
	var planned []struct{ Remove []snapshot }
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
	run(flags...)
	run("prune")
	var remaining []snapshot
	if err := json.Unmarshal(run("snapshots"), &remaining); err != nil || len(remaining) != len(initial)-len(remove) {
		t.Fatalf("remaining snapshots: %d, removed %d (%v)", len(remaining), len(remove), err)
	}
	for _, item := range remaining {
		if remove[item.ID] {
			t.Fatal("snapshot selected for deletion remains live")
		}
	}
	sendBackupResult(t, f, agent, *repo.MaintCommandID, "backup.maintain", map[string]any{"ok": true, "check_ok": true})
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
}
