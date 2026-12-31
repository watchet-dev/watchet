package backups_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	backupapi "github.com/watchet-dev/watchet/internal/hub/backups/api"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/proto"
)

type housekeepingModule struct{ schedulerFixtureModule }

func (m *housekeepingModule) Register(a *app.App, r *httpx.Router) error {
	if err := m.schedulerFixtureModule.Register(a, r); err != nil {
		return err
	}
	if err := m.service.RegisterRepositoryLifecycle(a.Servers, a.Maintenance); err != nil {
		return err
	}
	if err := m.service.RegisterHousekeeping(a.Maintenance, a.Jobs, 7); err != nil {
		return err
	}
	routes := backupapi.Routes{DB: a.DB, Access: a.Access, Backups: m.service, TrashDays: 7}
	return routes.Register(r, a.Clock)
}

func housekeepingFixture(t *testing.T, withSpy bool) (storageFixture, *housekeepingModule, string) {
	t.Helper()
	return housekeepingFixtureWithFloor(t, withSpy, 14)
}

func housekeepingFixtureWithFloor(t *testing.T, withSpy bool, minKeepDays int) (storageFixture, *housekeepingModule, string) {
	t.Helper()
	m := &housekeepingModule{}
	m.minKeepDays = minKeepDays
	m.dir = t.TempDir()
	m.free = &atomic.Int64{}
	m.free.Store(50 << 30)
	if withSpy {
		m.spy = &backupAlertSpy{}
	}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(m))
	f := enrollStorageFixture(t, h, m.dir)
	f.do(t, "POST", "?create=true", nil, 200)
	repo := h.Read(t, "SELECT id FROM backup_repos WHERE server_id=?", f.server)[0]["id"].(string)
	return f, m, repo
}

func TestS5_HK_1_S5_TOK_4_PruneBounds(t *testing.T) {
	f, _, repo := housekeepingFixture(t, true)
	h := f.hub
	day := h.Clock().Now().UTC().Truncate(24 * time.Hour)
	h.Clock().Advance(day.Add(24*time.Hour - time.Millisecond).Sub(h.Clock().Now()))
	now := h.Clock().Now().UnixMilli()
	h.Exec(t, "UPDATE settings SET retention_runs_d=1")
	h.Exec(t, "INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('src',?,'db','sqlite',1,1)", f.server)
	h.Exec(t, "INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('job','src',1,1,1)")
	for _, age := range []int64{1, 0} {
		id := db.NewID(h.Clock())
		h.Exec(t, `INSERT INTO backup_runs(id,job_id,trigger,command_id,created_ms) VALUES (?,'job','manual',?,?)`, id, id, now-(24*time.Hour).Milliseconds()-age)
	}
	h.Exec(t, `WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i<5001)
INSERT INTO backup_read_tokens(id,repo_id,token_hash,created_ms,expires_ms)
SELECT printf('token-%d',i), ?, CAST(printf('%032d',i) AS BLOB), 1, ? - (i!=0) FROM n`, repo, now-(30*24*time.Hour).Milliseconds())
	for _, old := range []bool{true, false} {
		name := nameOf(map[bool]string{true: "old", false: "fresh"}[old])
		stamp := now - (7 * 24 * time.Hour).Milliseconds()
		if old {
			stamp--
		}
		h.Exec(t, `INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,file_name,time_ms,received_ms,size_bytes,present,absent_ms)
VALUES (?,?,?,'db','db.sqlite',1,1,1,0,?)`, repo, name, name[:8], stamp)
	}
	path := filepath.Join(f.root, "restic-trash", f.server, day.AddDate(0, 0, -7).Format("2006-01-02"), "snapshots", nameOf("trash"))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("trash"), 0o600); err != nil {
		t.Fatal(err)
	}
	runHousekeeping(t, h, "backups_reconcile")
	h.AwaitHourlyMetrics(t)
	runHousekeeping(t, h, "maintenance_hourly")
	got := h.Read(t, `SELECT (SELECT count(*) FROM backup_runs) runs, (SELECT count(*) FROM backup_read_tokens) tokens,
(SELECT count(*) FROM backup_snapshots) snapshots, trash_bytes FROM backup_repos WHERE id=?`, repo)[0]
	if got["runs"] != int64(1) || got["tokens"] != int64(1) || got["snapshots"] != int64(1) || got["trash_bytes"] != int64(4096) {
		t.Fatalf("boundary state: %v", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	h.Clock().Advance(time.Millisecond)
	h.AwaitHourlyMetrics(t)
	for range 2 {
		runHousekeeping(t, h, "maintenance_hourly")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("trash remained after day end plus seven days: %v", err)
	}
	got = h.Read(t, `SELECT (SELECT count(*) FROM backup_runs) runs, (SELECT count(*) FROM backup_read_tokens) tokens,
(SELECT count(*) FROM backup_snapshots) snapshots, trash_bytes FROM backup_repos WHERE id=?`, repo)[0]
	if got["runs"] != int64(0) || got["tokens"] != int64(0) || got["snapshots"] != int64(0) || got["trash_bytes"] != int64(0) {
		t.Fatalf("pruned state: %v", got)
	}
}

func TestS5_HK_1_S5_SCH_2_S5_SCH_5_PruneKeepsRunsOfOpenSlots(t *testing.T) {
	f, m, _ := housekeepingFixture(t, true)
	h := f.hub
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "weekly")
	agent.Disconnect()
	waitPolicy(t, func() bool { return !m.app.Gateway.Connected(f.server) })
	job := h.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	now := h.Clock().Now().UTC()
	slot := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, time.UTC)
	for !slot.After(now) || slot.Weekday() != time.Monday {
		slot = slot.AddDate(0, 0, 1)
	}
	h.Exec(t, "UPDATE settings SET retention_runs_d=1")
	h.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=?,schedule='0 3 * * 1',schedule_from_ms=?,missed_checked_ms=? WHERE id=?`,
		now.UnixMilli(), slot.UnixMilli(), slot.UnixMilli()-1, job)
	schedule := func() {
		t.Helper()
		if err := m.service.Schedule(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	prune := func(at time.Time) {
		t.Helper()
		h.Clock().Set(at)
		h.AwaitHourlyMetrics(t)
		runHousekeeping(t, h, "maintenance_hourly")
	}
	runs := func() []map[string]any {
		t.Helper()
		return h.Read(t, `SELECT id FROM backup_runs WHERE job_id=?`, job)
	}
	h.Clock().Set(slot.Add(5 * time.Minute))
	schedule()
	claimed := runs()
	h.Exec(t, `UPDATE backup_runs SET status='success',finished_ms=?,snapshot_id=? WHERE job_id=?`,
		slot.Add(10*time.Minute).UnixMilli(), nameOf("weekly"), job)
	prune(slot.Add(26 * time.Hour))
	schedule()
	if got := runs(); len(claimed) != 1 || len(got) != 1 || got[0]["id"] != claimed[0]["id"] {
		t.Fatalf("a slot within its grace was claimed again after the prune: %v, then %v", claimed, got)
	}
	h.Clock().Set(slot.Add(84*time.Hour + 5*time.Minute))
	if err := m.service.CheckMissed(t.Context()); err != nil {
		t.Fatal(err)
	}
	if m.spy.count("backup_missed") != 0 {
		t.Fatal("a slot satisfied by a pruned run opened backup_missed")
	}
	prune(slot.Add(85 * time.Hour))
	if got := runs(); len(got) != 0 {
		t.Fatalf("a checked slot past its grace kept runs beyond retention: %v", got)
	}
}

func runHousekeeping(t *testing.T, h *apptest.Hub, name string) {
	t.Helper()
	waitPolicy(t, func() bool {
		err := h.RunJob(name)
		if errors.Is(err, jobs.ErrRunning) {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		return true
	})
}

func TestS5_HK_2_S5_MAI_4_ReconcileHourlyAndAfterMaintenance(t *testing.T) {
	f, m, repo := housekeepingFixture(t, true)
	h := f.hub
	returned, lost, unknown := nameOf("returned"), nameOf("lost"), nameOf("unknown")
	h.Exec(t, `INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,file_name,time_ms,received_ms,size_bytes,present,absent_ms)
VALUES (?,?,?,'db','db.sqlite',1,1,8,0,2),(?,?,?,'db','db.sqlite',1,1,4,1,NULL)`, repo, returned, returned[:8], repo, lost, lost[:8])
	f.do(t, "POST", "snapshots/"+unknown, strings.NewReader("unknown"), 200)
	f.do(t, "POST", "snapshots/"+returned, strings.NewReader("returned"), 200)
	if err := h.RunJob("backups_reconcile"); err != nil {
		t.Fatal(err)
	}
	got := h.Read(t, "SELECT used_bytes,unknown_snapshots FROM backup_repos WHERE id=?", repo)[0]
	if got["used_bytes"] != int64(2*4096) || got["unknown_snapshots"] != int64(1) {
		t.Fatalf("repository counters: %v", got)
	}
	rows := h.Read(t, "SELECT present,absent_ms FROM backup_snapshots WHERE snapshot_id=?", lost)
	if rows[0]["present"] != int64(0) || rows[0]["absent_ms"] != h.Clock().Now().UnixMilli() {
		t.Fatalf("missing snapshot: %v", rows)
	}
	if rows := h.Read(t, "SELECT present,absent_ms FROM backup_snapshots WHERE snapshot_id=?", returned); rows[0]["present"] != int64(1) || rows[0]["absent_ms"] != nil {
		t.Fatalf("returned snapshot: %v", rows)
	}
	agent := connectPolicyAgent(t, f, &m.policyModule)
	maintaining, _, err := m.service.MaintainNow(t.Context(), schedulerWorkspace(t, f), repo, nil)
	if err != nil || maintaining.MaintCommandID == nil {
		t.Fatalf("start maintenance: %v %+v", err, maintaining)
	}
	command := *maintaining.MaintCommandID
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if frame, err := agent.Receive(ctx); err != nil || frame.ID != command {
		t.Fatalf("maintenance delivery: %+v %v", frame, err)
	}
	f.do(t, "POST", "snapshots/"+lost, strings.NewReader("lost"), 200)
	sendBackupResult(t, f, agent, command, "backup.maintain", map[string]any{"ok": true, "check_ok": true})
	waitPolicy(t, func() bool {
		return h.Read(t, "SELECT present FROM backup_snapshots WHERE snapshot_id=?", lost)[0]["present"] == int64(1)
	})
}

// The agent's session is read by whoever takes the result: a storage that is slow to list must not hold it.
func TestS5_MAI_4_SlowStorageHoldsUpNoResult(t *testing.T) {
	f, m := newBucketFixture(t, "hub", "Enabled", nil)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	repo, snapshot := fixtureRepo(t, f), nameOf("snapshot")
	f.do(t, "POST", "snapshots/"+snapshot, strings.NewReader("snapshot"), 200)
	f.hub.Exec(t, `INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,file_name,time_ms,received_ms,size_bytes,present,absent_ms)
VALUES (?,?,?,'db','db.sqlite',1,1,8,0,2)`, repo, snapshot, snapshot[:8])
	agent := connectPolicyAgent(t, f, &m.policyModule)
	maintaining, _, err := m.service.MaintainNow(t.Context(), schedulerWorkspace(t, f), repo, nil)
	if err != nil || maintaining.MaintCommandID == nil {
		t.Fatalf("start maintenance: %v %+v", err, maintaining)
	}
	command := *maintaining.MaintCommandID
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if frame, err := agent.Receive(ctx); err != nil || frame.ID != command {
		t.Fatalf("maintenance delivery: %+v %v", frame, err)
	}
	listed, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	answer := sync.OnceFunc(func() { close(release) })
	defer answer()
	m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodGet && r.URL.Query().Has("prefix") {
			once.Do(func() { close(listed) })
			<-release
		}
		return 0
	})
	sendBackupResult(t, f, agent, command, "backup.maintain", map[string]any{"ok": true, "check_ok": true})
	select {
	case <-listed:
	case <-time.After(10 * time.Second):
		t.Fatal("the repository is not listed after its maintenance")
	}
	answer()
	waitPolicy(t, func() bool {
		return f.hub.Read(t, "SELECT present FROM backup_snapshots WHERE snapshot_id=?", snapshot)[0]["present"] == int64(1)
	})
}

func sendBackupResult(t *testing.T, f storageFixture, agent *gatewaytest.Agent, command, name string, result map[string]any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	data, err := json.Marshal(map[string]any{"name": name, "ok": true, "result": result})
	if err != nil {
		t.Fatal(err)
	}
	id := db.NewID(f.hub.Clock())
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: id, Re: &command, Type: "command_result", TS: f.hub.Clock().Now().Unix(), Data: data,
	}); err != nil {
		t.Fatal(err)
	}
	if frame, err := agent.Receive(ctx); err != nil || frame.Type != "ack" || frame.Re == nil || *frame.Re != id {
		t.Fatalf("result acknowledgement: %+v %v", frame, err)
	}
}

func TestS5_ALR_3_S5_ALR_4_AlertFieldsMuteAndLifecycle(t *testing.T) {
	f, m, repo := housekeepingFixture(t, false)
	h := f.hub
	agent := connectPolicyAgent(t, f, &m.policyModule)
	workspace := schedulerWorkspace(t, f)
	server := h.Read(t, "SELECT name FROM servers WHERE id=?", f.server)[0]["name"].(string)
	reportSources(t, f, agent, "db")
	job := h.Read(t, "SELECT id FROM backup_jobs")[0]["id"].(string)
	now := h.Clock().Now()
	h.Exec(t, `INSERT INTO notification_channels(id,workspace_id,name,type,is_default,config,created,updated)
VALUES ('fixture-channel',?,'fixture','ntfy',1,'{}',1,1)`, workspace)
	h.Exec(t, "UPDATE servers SET muted_until_ms=? WHERE id=?", now.Add(time.Hour).UnixMilli(), f.server)
	enabled := true
	setEnabled := func() {
		t.Helper()
		if _, err := m.service.UpdateJob(t.Context(), workspace, job, "cli", backups.JobPatch{Enabled: &enabled}); err != nil {
			t.Fatal(err)
		}
	}
	failRun := func() {
		t.Helper()
		run, _, err := m.service.RunNow(t.Context(), workspace, job, nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		if frame, err := agent.Receive(ctx); err != nil || frame.ID != run.CommandID {
			t.Fatalf("backup delivery: %+v %v", frame, err)
		}
		sendBackupResult(t, f, agent, run.CommandID, "backup.run", map[string]any{"ok": false, "error": strings.Repeat("é", 250)})
	}
	openCount := func(kind string) int64 {
		return h.Read(t, "SELECT count(*) AS n FROM incidents WHERE kind=? AND state='open'", kind)[0]["n"].(int64)
	}
	setEnabled()
	failRun()
	rows := h.Read(t, "SELECT source_name,source_id,url,cause,last_notified_ms FROM incidents WHERE kind='backup_failed'")
	if len(rows) != 1 || rows[0]["source_name"] != "db @ "+server || rows[0]["source_id"] != job ||
		rows[0]["url"] != "/w/matrix-w/backups/"+job || rows[0]["cause"] != strings.Repeat("é", 150) || rows[0]["last_notified_ms"] != nil {
		t.Fatalf("muted job incident: %v", rows)
	}
	snapshot := nameOf("guarded")
	f.do(t, "POST", "snapshots/"+snapshot, strings.NewReader("guarded"), 200)
	f.do(t, "DELETE", "snapshots/"+snapshot, nil, 403)
	rows = h.Read(t, "SELECT source_name,url,last_notified_ms FROM incidents WHERE kind='backup_unexpected_delete'")
	if len(rows) != 1 || rows[0]["source_name"] != server || rows[0]["url"] != "/w/matrix-w/backups?repo="+repo || rows[0]["last_notified_ms"] == nil {
		t.Fatalf("mandatory point for muted server: %v", rows)
	}
	enabled = false
	setEnabled()
	if openCount("backup_failed") != 0 {
		t.Fatal("disabling the job left its incident open")
	}
	enabled = true
	setEnabled()
	failRun()
	if openCount("backup_failed") != 1 {
		t.Fatal("the enabled job opened no incident")
	}
	reportSources(t, f, agent)
	if openCount("backup_failed") != 0 {
		t.Fatal("removing the source left its incident open")
	}
	reportSources(t, f, agent, "db")
	h.Exec(t, "UPDATE workspaces SET status='suspended' WHERE id=?", workspace)
	if err := m.app.DB.Write(t.Context(), func(tx *db.Tx) error {
		return m.app.Alerting.Open(tx.Context(), tx, alerting.Event{
			WorkspaceID: workspace, SourceType: "backup_job", SourceID: job, SourceName: "db @ " + server,
			Kind: "backup_failed", Severity: alerting.Critical, Reason: "backup failed", URL: "/w/matrix-w/backups/" + job,
		})
	}); err != nil {
		t.Fatal(err)
	}
	if openCount("backup_failed") != 0 {
		t.Fatal("suspended workspace recorded a failed backup incident")
	}
	f.do(t, "DELETE", "snapshots/"+snapshot, nil, 401)
	if rows = h.Read(t, "SELECT id FROM incidents WHERE kind='backup_unexpected_delete'"); len(rows) != 1 {
		t.Fatalf("suspended workspace created a point incident: %v", rows)
	}
	h.Exec(t, "UPDATE workspaces SET status='active' WHERE id=?", workspace)
	failRun()
	maintaining, _, err := m.service.MaintainNow(t.Context(), workspace, repo, nil)
	if err != nil || maintaining.MaintCommandID == nil {
		t.Fatalf("start maintenance: %v %+v", err, maintaining)
	}
	command := *maintaining.MaintCommandID
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if frame, err := agent.Receive(ctx); err != nil || frame.ID != command {
		t.Fatalf("maintenance delivery: %+v %v", frame, err)
	}
	sendBackupResult(t, f, agent, command, "backup.maintain", map[string]any{"ok": false, "check_ok": false})
	for _, kind := range []string{"backup_failed", "backup_check_failed", "backup_maintenance_failed"} {
		if openCount(kind) != 1 {
			t.Fatalf("%s did not open once", kind)
		}
	}
	if err := m.app.DB.Write(t.Context(), func(tx *db.Tx) error {
		return m.app.Servers.Delete(tx.Context(), tx, workspace, f.server, "cli")
	}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"backup_failed", "backup_check_failed", "backup_maintenance_failed"} {
		if openCount(kind) != 0 {
			t.Fatalf("archiving the server left %s open", kind)
		}
	}
}

func TestS5_HK_3_S5_POL_6_RestoreReportsClosedWindows(t *testing.T) {
	f, m, repo := housekeepingFixture(t, true)
	now := f.hub.Clock().Now().UnixMilli()
	f.hub.Exec(t, "UPDATE backup_repos SET window_command_id='maintenance',window_open_ms=?,window_close_ms=? WHERE id=?", now-1, now+time.Minute.Milliseconds(), repo)
	hooks := m.app.SelfBackup.RestoreHooks()
	var report bytes.Buffer
	if err := m.app.DB.Write(t.Context(), func(tx *db.Tx) error {
		return hooks[len(hooks)-1](tx.Context(), tx, &report)
	}); err != nil {
		t.Fatal(err)
	}
	if got := f.hub.Read(t, "SELECT window_close_ms FROM backup_repos WHERE id=?", repo)[0]["window_close_ms"]; got != now || !strings.Contains(report.String(), "1 backup maintenance window closed") {
		t.Fatalf("restore window close=%v, report=%q", got, report.String())
	}
}

// A repository that "watchet dumps repo purge" removed gives its bytes back to the workspace at the next hourly
// reconcile (S5-BUD-5): the command runs in another process.
func TestS5_BUD_5_PurgedRepositoryLeavesTheQuota(t *testing.T) {
	f, m, repo := housekeepingFixture(t, true)
	f.hub.Exec(t, "UPDATE workspaces SET limit_backup_gb=1")
	path := filepath.Join(f.root, "restic", f.server, "stored")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 1<<30); err != nil {
		t.Fatal(err)
	}
	runHousekeeping(t, f.hub, "backups_reconcile")
	g := f
	g.server, g.token = f.hub.Enroll(t, f.hub.Read(t, "SELECT slug FROM workspaces")[0]["slug"].(string))
	g.do(t, "POST", "?create=true", nil, 200)
	upload := func(status int) {
		t.Helper()
		g.do(t, "POST", "index/"+nameOf("index"), strings.NewReader("index"), status)
	}
	upload(507)
	f.hub.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason='server_deleted' WHERE id=?", repo)
	if err := m.storage.PurgeRepository(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	runHousekeeping(t, f.hub, "backups_reconcile")
	upload(200)
}
