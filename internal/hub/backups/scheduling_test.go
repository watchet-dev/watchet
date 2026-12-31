package backups_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/proto"
)

type schedulerFixtureModule struct {
	policyModule
	service *backups.Service
}

func (m *schedulerFixtureModule) Register(a *app.App, r *httpx.Router) error {
	if err := m.policyModule.Register(a, r); err != nil {
		return err
	}
	m.service = backups.NewService(m.storage, 3, func() string { return "https://machine.example" })
	return m.service.RegisterScheduling(a.Jobs)
}

func schedulerFixture(t *testing.T) (storageFixture, *schedulerFixtureModule) {
	t.Helper()
	m := &schedulerFixtureModule{policyModule: policyModule{
		storageModule: storageModule{dir: t.TempDir()}, spy: &backupAlertSpy{}, free: &atomic.Int64{},
	}}
	m.free.Store(50 << 30)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(m))
	return enrollStorageFixture(t, h, m.dir), m
}

func schedulerWorkspace(t *testing.T, f storageFixture) string {
	t.Helper()
	return f.hub.Read(t, `SELECT workspace_id FROM servers WHERE id=?`, f.server)[0]["workspace_id"].(string)
}

func reportSources(t *testing.T, f storageFixture, agent *gatewaytest.Agent, names ...string) {
	t.Helper()
	sources := make([]map[string]any, 0, len(names))
	for _, name := range names {
		sources = append(sources, map[string]any{"name": name, "type": "postgres", "database": "app", "docker": "db", "tool_version": "pg_dump 16"})
	}
	sendAgentStatus(t, f, agent, map[string]any{"sources": sources})
}

// sendAgentStatus reports the given source fields with the rest of the agent's status.
func sendAgentStatus(t *testing.T, f storageFixture, agent *gatewaytest.Agent, fields map[string]any) {
	t.Helper()
	data := map[string]any{"restic_version": "restic 0.20.0", "repo": map[string]any{"initialized": false, "password_confirmed_at": 1234}}
	maps.Copy(data, fields)
	message, _ := json.Marshal(map[string]any{"name": "backup.agent_status", "data": data})
	id := db.NewID(f.hub.Clock())
	// A guard against hangs, not a speed limit: tests with restic run side by side.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := agent.Send(ctx, proto.Envelope{V: 1, ID: id, Type: "report", TS: f.hub.Clock().Now().Unix(), Data: message}); err != nil {
		t.Fatal(err)
	}
	frame, err := agent.Receive(ctx)
	if err != nil || frame.Type != "ack" || frame.Re == nil || *frame.Re != id {
		t.Fatalf("agent report ack: %+v %v", frame, err)
	}
}

func TestS5_SRC_1_S5_SRC_2_S5_SRC_3_ReportsUpsertAndCapSources(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	names := make([]string, 100)
	for i := range names {
		names[i] = fmt.Sprintf("db-%03d", i)
	}
	reportSources(t, f, agent, names...)
	if got := f.hub.Read(t, `SELECT count(*) AS n FROM backup_jobs WHERE enabled=0`); got[0]["n"] != int64(100) {
		t.Fatalf("report created incorrect jobs: %v", got)
	}
	reportSources(t, f, agent, "db-000", "BAD")
	if got := f.hub.Read(t, `SELECT count(*) AS n FROM backup_sources WHERE present=1`); got[0]["n"] != int64(100) {
		t.Fatalf("invalid report changed sources: %v", got)
	}
	reportSources(t, f, agent, names[1:]...)
	f.hub.Clock().Advance(time.Second)
	reportSources(t, f, agent, names[2:]...)
	reportSources(t, f, agent, append(names[2:], "new")...)
	if got := f.hub.Read(t, `SELECT name,present FROM backup_sources WHERE name IN ('db-000','db-001','new') ORDER BY name`); len(got) != 2 || got[0]["name"] != "db-001" || got[0]["present"] != int64(0) || got[1]["name"] != "new" {
		t.Fatalf("oldest absent source not evicted: %v", got)
	}
	if got := f.hub.Read(t, `SELECT restic_version,password_confirmed_ms FROM backup_repos WHERE server_id=?`, f.server); len(got) != 1 || got[0]["restic_version"] != "restic 0.20.0" || got[0]["password_confirmed_ms"] != int64(1234000) {
		t.Fatalf("repository state: %v", got)
	}
	if config := m.service.AgentConfig(f.server); config == nil || config.RepoURL != "https://machine.example/api/watchet/restic/"+f.server+"/" {
		t.Fatalf("backup config %+v", config)
	}
}

func TestS5_ALR_6_RemovedSourceOfAnEnabledJobIsToldOnce(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "on", "off", "stays")
	f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1, enabled_ms=1 WHERE source_id IN (SELECT id FROM backup_sources WHERE name='on')`)
	reportSources(t, f, agent, "stays")
	reportSources(t, f, agent, "stays")
	if got := m.spy.count("backup_source_removed"); got != 1 {
		t.Fatalf("%d notices, want 1", got)
	}
}

func TestS5_SRC_4_FileErrorKeepsSourcesAndJobs(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app", "gone", "shop")
	reportSources(t, f, agent, "app", "shop")
	resolved := m.spy.count("resolved:backup_job")
	f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1, enabled_ms=1 WHERE source_id IN (SELECT id FROM backup_sources WHERE name='app')`)
	state := func() string {
		return fmt.Sprint(f.hub.Read(t, `SELECT s.name,s.present,s.error,s.tool_version,j.id FROM backup_sources s JOIN backup_jobs j ON j.source_id=s.id ORDER BY s.name`))
	}
	before := state()
	// The same without the reason is the report of no agent: it changes nothing.
	sendAgentStatus(t, f, agent, map[string]any{"sources": nil})
	if after := state(); after != before {
		t.Fatalf("a report without sources changed them: %s, was %s", after, before)
	}
	for range 2 {
		sendAgentStatus(t, f, agent, map[string]any{"sources": nil, "sources_error": "line 1: expected the sources key"})
		rows := f.hub.Read(t, `SELECT name,present,error FROM backup_sources ORDER BY name`)
		want := "line 1: expected the sources key"
		if len(rows) != 3 || rows[0]["present"] != int64(1) || rows[0]["error"] != want || rows[1]["present"] != int64(0) || rows[1]["error"] != "" ||
			rows[2]["present"] != int64(1) || rows[2]["error"] != want {
			t.Fatalf("sources after a file error: %v", rows)
		}
	}
	if got := m.spy.count("resolved:backup_job"); got != resolved {
		t.Fatalf("a file error resolved the alerts of %d sources", got-resolved)
	}
	// Past the default daily slot at 03:00 and its jitter.
	f.hub.Clock().Advance(3*time.Hour + 6*time.Minute)
	if err := m.service.Schedule(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rows := f.hub.Read(t, `SELECT DISTINCT s.name FROM backup_runs r JOIN backup_jobs j ON j.id=r.job_id JOIN backup_sources s ON s.id=j.source_id`); len(rows) != 1 || rows[0]["name"] != "app" {
		t.Fatalf("scheduled runs with a file error: %v", rows)
	}
}

func TestS5_SRC_4_GoodReportClearsTheFileError(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app", "shop")
	sendAgentStatus(t, f, agent, map[string]any{"sources": nil, "sources_error": strings.Repeat("e", 600)})
	if rows := f.hub.Read(t, `SELECT length(error) AS n FROM backup_sources WHERE present=1`); len(rows) != 2 || rows[0]["n"] != int64(500) {
		t.Fatalf("cut file error: %v", rows)
	}
	reportSources(t, f, agent, "app")
	rows := f.hub.Read(t, `SELECT name,present,error FROM backup_sources ORDER BY name`)
	if rows[0]["present"] != int64(1) || rows[0]["error"] != "" || rows[1]["present"] != int64(0) {
		t.Fatalf("sources after the file was fixed: %v", rows)
	}
	// An empty list alone is a file without sources, or none, from an agent of any version.
	reportSources(t, f, agent)
	if rows := f.hub.Read(t, `SELECT id FROM backup_sources WHERE present=1`); len(rows) != 0 || m.spy.count("resolved:backup_job") != 2 {
		t.Fatalf("an empty list kept %d sources", len(rows))
	}
}

func TestS5_SCH_1_SchedulesAreUTC(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app")
	// An agent that reports another zone changes nothing: schedules are read in UTC.
	f.hub.Exec(t, `UPDATE servers SET host_info=json_set(host_info,'$.tz','Europe/Berlin') WHERE id=?`, f.server)
	f.hub.Exec(t, `UPDATE backup_jobs SET schedule='0 3 * * *', enabled=1, enabled_ms=coalesce(enabled_ms, 1)`)
	views, err := m.service.ListJobs(t.Context(), schedulerWorkspace(t, f), backups.ListFilter{Limit: 50})
	if err != nil || len(views) != 1 {
		t.Fatalf("jobs %v %v", views, err)
	}
	now := f.hub.Clock().Now().UTC()
	want := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, time.UTC)
	if !want.After(now) {
		want = want.AddDate(0, 0, 1)
	}
	if v := views[0]; v.TimeZone != "UTC" || v.NextRunMS == nil || *v.NextRunMS != want.UnixMilli() {
		t.Fatalf("job view zone %s, next run %v, want UTC at %s", v.TimeZone, v.NextRunMS, want)
	}
}

func TestS5_SCH_1_S5_SCH_7_Intervals(t *testing.T) {
	start := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
	for _, schedule := range []string{"*/30 * * * *", "0 0 30 2 *", "0 0 31 4 *"} {
		if err := backups.ValidateSchedule(schedule, start); err == nil {
			t.Fatalf("accepted %q: slots under an hour apart or none within a year", schedule)
		}
	}
	for _, schedule := range []string{"0 * * * *", "0 2 * * *", "0 3 * * 0"} {
		if err := backups.ValidateSchedule(schedule, start); err != nil {
			t.Fatalf("schedule %q: %v", schedule, err)
		}
	}
	latest := backups.LatestSlot("30 2 * * *", time.Date(2026, 3, 29, 15, 0, 0, 0, time.UTC))
	if !latest.Equal(time.Date(2026, 3, 29, 2, 30, 0, 0, time.UTC)) {
		t.Fatalf("latest slot %v", latest)
	}
	if jitter := backups.SlotJitter("job", latest); jitter < 0 || jitter >= 300*time.Second || jitter != backups.SlotJitter("job", latest) {
		t.Fatalf("invalid jitter %s", jitter)
	}
}

func TestS5_SCH_2_S5_SCH_3_S5_SCH_4_S5_RES_1_RunLifecycle(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app")
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	workspace := schedulerWorkspace(t, f)
	request := "request-1"
	run, _, err := m.service.RunNow(t.Context(), workspace, job, &request)
	if err != nil || run.Status != "queued" {
		t.Fatalf("run now: %+v %v", run, err)
	}
	if retry, reused, err := m.service.RunNow(t.Context(), workspace, job, &request); err != nil || retry.ID != run.ID || !reused {
		t.Fatalf("retry did not reuse %s: %+v %t %v", run.ID, retry, reused, err)
	}
	if _, _, err := m.service.RunNow(t.Context(), workspace, job, nil); !errors.Is(err, backups.ErrBackupRunning) {
		t.Fatalf("concurrent manual run: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	command, err := agent.Receive(ctx)
	if err != nil || command.ID != run.CommandID {
		t.Fatalf("command %v %v", command, err)
	}
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.hub.Clock()), Re: &command.ID, Type: "command_progress",
		TS: f.hub.Clock().Now().Unix(), Data: []byte(`{"state":"running","bytes":12}`),
	}); err != nil {
		t.Fatal(err)
	}
	waitPolicy(t, func() bool {
		got, err := backups.ReadRun(ctx, m.app.DB.Reader(), workspace, run.ID)
		return err == nil && got.Status == "running" && got.StartedMS != nil
	})
	id := nameOf("snapshot fixture")
	uploadedSnapshot(t, f, "snapshot fixture")
	result := fmt.Appendf(nil, `{"name":"backup.run","ok":true,"started_at":1,"finished_at":2,"result":{"ok":true,"snapshot":{"id":%q,"short_id":%q,"time":1234,"size":12,"file":"app.dump"},"dump_bytes":12,"added_bytes":3,"duration_ms":13,"log_tail":""},"error":null}`, id, id[:8])
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.hub.Clock()), Re: &command.ID, Type: "command_result",
		TS: f.hub.Clock().Now().Unix(), Data: result,
	}); err != nil {
		t.Fatal(err)
	}
	waitPolicy(t, func() bool {
		got, err := backups.ReadRun(ctx, m.app.DB.Reader(), workspace, run.ID)
		return err == nil && got.Status == "success" && got.SnapshotID != nil && *got.SnapshotID == id
	})
	agent.Disconnect()
	waitPolicy(t, func() bool { return !m.app.Gateway.Connected(f.server) })
	if _, _, err := m.service.RunNow(t.Context(), workspace, job, nil); !errors.Is(err, gateway.ErrAgentOffline) {
		t.Fatalf("offline run now: %v", err)
	}
	slot := f.hub.Clock().Now().Truncate(time.Hour)
	f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=?,schedule='0 * * * *',schedule_from_ms=? WHERE id=?`, slot.UnixMilli(), slot.UnixMilli(), job)
	f.hub.Clock().Advance(5 * time.Minute)
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			if err := m.service.Schedule(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if got := f.hub.Read(t, `SELECT count(*) AS n FROM backup_runs WHERE trigger='schedule' AND job_id=?`, job); got[0]["n"] != int64(1) {
		t.Fatalf("scheduled slot claimed more than once or not at all: %v", got)
	}
}

func TestS5_A3_AgentDisconnectsAtTwoDailySlots(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "daily")
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	now := f.hub.Clock().Now().UTC()
	slot := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, time.UTC)
	if !slot.After(now) {
		slot = slot.AddDate(0, 0, 1)
	}
	f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=?,schedule_from_ms=?,missed_checked_ms=? WHERE id=?`,
		now.UnixMilli(), slot.UnixMilli(), slot.UnixMilli()-1, job)
	disconnect := func() {
		t.Helper()
		agent.Disconnect()
		waitPolicy(t, func() bool { return !m.app.Gateway.Connected(f.server) })
	}
	claim := func(due time.Time) {
		t.Helper()
		f.hub.Clock().Set(due.Add(5 * time.Minute))
		if err := m.service.Schedule(t.Context()); err != nil {
			t.Fatal(err)
		}
		rows := f.hub.Read(t, `SELECT status FROM backup_runs WHERE job_id=? AND slot_ms=?`, job, due.UnixMilli())
		if len(rows) != 1 || rows[0]["status"] != "queued" {
			t.Fatalf("offline claim: %v", rows)
		}
	}
	disconnect()
	claim(slot)
	f.hub.Clock().Set(slot.Add(time.Hour))
	agent = connectPolicyAgent(t, f, &m.policyModule)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	command, err := agent.Receive(ctx)
	if err != nil || command.Type != "command" {
		t.Fatalf("redelivery: %+v, %v", command, err)
	}
	snapshot := nameOf("offline success")
	uploadedSnapshot(t, f, "offline success")
	result := fmt.Appendf(nil, `{"name":"backup.run","ok":true,"result":{"ok":true,"snapshot":{"id":%q,"short_id":%q,"file":"daily.dump","time":1234,"size":10},"dump_bytes":10,"added_bytes":6,"duration_ms":10}}`, snapshot, snapshot[:8])
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.hub.Clock()), Re: &command.ID, Type: "command_result", Data: result,
		TS: f.hub.Clock().Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	if ack, err := agent.Receive(ctx); err != nil || ack.Type != "ack" {
		t.Fatalf("redelivery result acknowledgement: %+v %v", ack, err)
	}
	disconnect()
	next := slot.AddDate(0, 0, 1)
	claim(next)
	if m.spy.count("backup_missed") != 0 || m.spy.count("backup_failed") != 0 {
		t.Fatal("the first slot opened an incident despite a timely success")
	}
	f.hub.Clock().Set(next.Add(12*time.Hour + 5*time.Minute))
	if err := m.service.CheckMissed(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitPolicy(t, func() bool { return m.spy.count("backup_missed") > 0 && m.spy.count("backup_failed") > 0 })
	// The spy can see the incident before its transaction commits, so the run row is awaited too.
	var rows []map[string]any
	waitPolicy(t, func() bool {
		rows = f.hub.Read(t, `SELECT status,error FROM backup_runs WHERE job_id=? AND slot_ms=?`, job, next.UnixMilli())
		return len(rows) == 1 && rows[0]["status"] != "queued"
	})
	if rows[0]["status"] != "failed" || rows[0]["error"] != "agent offline" {
		t.Fatalf("expired offline slot: %v", rows)
	}
}

func TestS5_RET_1_S5_RET_2_S5_RET_3_S5_RET_4_S5_RET_5_S5_SCH_6_PendingRetention(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "db")
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	workspace := schedulerWorkspace(t, f)
	if (backups.Retention{}).Valid() || (backups.Retention{Last: 1001}).Valid() {
		t.Fatal("accepted invalid retention")
	}
	mixed := backups.Retention{Last: 4, Daily: 1, Weekly: 4, Monthly: 6}
	updated, err := m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Retention: &mixed})
	if err != nil || updated.RetentionPending == nil || updated.RetentionEffectiveMS == nil || updated.Retention != `{"last":4,"daily":7,"weekly":4,"monthly":6}` {
		t.Fatalf("mixed retention: %+v %v", updated, err)
	}
	deadline := *updated.RetentionEffectiveMS
	f.hub.Clock().Advance(time.Minute)
	updated, err = m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Retention: &mixed})
	if err != nil || updated.RetentionEffectiveMS == nil || *updated.RetentionEffectiveMS != deadline || m.spy.count("backup_retention_lowered") != 1 {
		t.Fatalf("retried lowering changed the pending date: %+v %v", updated, err)
	}
	lower := backups.Retention{Last: 2, Daily: 1, Weekly: 4, Monthly: 6}
	updated, err = m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Retention: &lower})
	if err != nil || updated.RetentionEffectiveMS == nil || *updated.RetentionEffectiveMS <= deadline {
		t.Fatalf("new pending request did not replace the date: %+v %v", updated, err)
	}
	updated, err = m.service.CancelPendingRetention(t.Context(), workspace, job, "system")
	if err != nil || updated.RetentionPending != nil || updated.RetentionEffectiveMS != nil {
		t.Fatalf("cancel pending: %+v %v", updated, err)
	}
	enabled := true
	updated, err = m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Enabled: &enabled, Retention: &lower})
	if err != nil || !updated.Enabled || updated.EnabledMS == nil || updated.MissedCheckedMS != *updated.EnabledMS {
		t.Fatalf("enable job: %+v %v", updated, err)
	}
	enabled = false
	updated, err = m.service.UpdateJob(t.Context(), workspace, job, "system", backups.JobPatch{Enabled: &enabled})
	if err != nil || updated.Enabled || updated.RetentionPending == nil || m.spy.count("resolved:backup_job") != 1 {
		t.Fatalf("disabling changed retention or did not resolve alerts: %+v %v", updated, err)
	}
	f.hub.Clock().Advance(7 * 24 * time.Hour)
	if err := m.service.ApplyPendingRetention(t.Context()); err != nil {
		t.Fatal(err)
	}
	updated, err = backups.ReadJob(t.Context(), m.app.DB.Reader(), workspace, job)
	if err != nil || updated.RetentionPending != nil || updated.Retention != `{"last":2,"daily":1,"weekly":4,"monthly":6}` {
		t.Fatalf("due retention not applied: %+v %v", updated, err)
	}
}

func TestS5_MAI_1_S5_MAI_2_S5_MAI_3_S5_MAI_4_S5_POL_2_MaintenanceClaimAndWindow(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "db")
	workspace := schedulerWorkspace(t, f)
	id := f.hub.Read(t, `SELECT id FROM backup_repos WHERE server_id=?`, f.server)[0]["id"].(string)
	request := "maintenance-1"
	repo, reused, err := m.service.MaintainNow(t.Context(), workspace, id, &request)
	if err != nil || reused || repo.MaintCommandID == nil {
		t.Fatalf("maintenance now: %+v %t %v", repo, reused, err)
	}
	prior, reused, err := m.service.MaintainNow(t.Context(), workspace, id, &request)
	if err != nil || !reused || prior.MaintCommandID == nil || *prior.MaintCommandID != *repo.MaintCommandID {
		t.Fatalf("maintenance retry: %+v %t %v", prior, reused, err)
	}
	if _, _, err := m.service.MaintainNow(t.Context(), workspace, id, nil); !errors.Is(err, backups.ErrBackupRunning) {
		t.Fatalf("parallel maintenance: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	frame, err := agent.Receive(ctx)
	var command proto.Command
	if err != nil || frame.ID != *repo.MaintCommandID || json.Unmarshal(frame.Data, &command) != nil || command.Name != "backup.maintain" || command.TimeoutS != 14400 {
		t.Fatalf("maintenance command %+v %v", frame, err)
	}
	var body map[string]any
	if err := json.Unmarshal(command.Args, &body); err != nil || body["keep_within_days"] != float64(15) || body["check_subset_pct"] != float64(5) || len(body["policies"].([]any)) != 1 {
		t.Fatalf("maintenance policies %+v %v", body, err)
	}
	result := []byte(`{"name":"backup.maintain","ok":true,"started_at":1,"finished_at":2,"result":{"ok":true,"check_ok":true},"error":null}`)
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.hub.Clock()), Re: &frame.ID, Type: "command_result", Data: result,
		TS: f.hub.Clock().Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	waitPolicy(t, func() bool {
		got, err := backups.ReadRepo(ctx, m.app.DB.Reader(), workspace, id)
		return err == nil && got.LastCheckOK != nil && *got.LastCheckOK && got.WindowCloseMS != nil
	})
	if _, _, err := m.service.MaintainNow(t.Context(), workspace, id, nil); !errors.Is(err, backups.ErrBackupRunning) {
		t.Fatalf("maintenance during window close: %v", err)
	}
	now := f.hub.Clock().Now().UTC()
	sunday := time.Date(now.Year(), now.Month(), now.Day(), 4, 0, 0, 0, time.UTC)
	for !sunday.After(now.Add(15*time.Minute)) || sunday.Weekday() != time.Sunday {
		sunday = sunday.AddDate(0, 0, 1)
	}
	f.hub.Clock().Set(sunday.Add(time.Minute))
	if err := m.service.ScheduleMaintenance(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rows := f.hub.Read(t, `SELECT maint_command_id FROM backup_repos WHERE id=?`, id); rows[0]["maint_command_id"] != *repo.MaintCommandID {
		t.Fatalf("weekly maintenance of a repository nobody initialized: %v", rows)
	}
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	if err := m.service.ScheduleMaintenance(t.Context()); err != nil {
		t.Fatal(err)
	}
	scheduled, err := backups.ReadRepo(t.Context(), m.app.DB.Reader(), workspace, id)
	if err != nil || scheduled.MaintSlotMS == nil || *scheduled.MaintSlotMS != sunday.UnixMilli() ||
		scheduled.MaintCommandID == nil || *scheduled.MaintCommandID == *repo.MaintCommandID {
		t.Fatalf("weekly maintenance was not claimed: %+v %v", scheduled, err)
	}
}

func TestS5_SCH_5_S5_7_LateSuccessDoesNotSatisfyMissedSlot(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "db")
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	start := f.hub.Clock().Now().Truncate(time.Hour)
	f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=?,schedule='0 * * * *',schedule_from_ms=?,missed_checked_ms=? WHERE id=?`,
		start.UnixMilli(), start.UnixMilli(), start.UnixMilli()-1, job)
	f.hub.Clock().Advance(3 * time.Hour)
	now := f.hub.Clock().Now().UnixMilli()
	f.hub.Exec(t, `INSERT INTO backup_runs(id,job_id,trigger,slot_ms,command_id,status,created_ms,finished_ms,snapshot_id)
VALUES (?,?, 'schedule', ?, 'fixture-command', 'success', ?, ?, ?)`, db.NewID(f.hub.Clock()), job, start.UnixMilli(), start.UnixMilli(), now, nameOf("late"))
	if err := m.service.CheckMissed(t.Context()); err != nil {
		t.Fatal(err)
	}
	row := f.hub.Read(t, `SELECT missed_since_ms FROM backup_jobs WHERE id=?`, job)[0]
	if row["missed_since_ms"] != start.UnixMilli() || m.spy.count("backup_missed") == 0 {
		t.Fatalf("late result satisfied expired slot: %v", row)
	}
}

func TestS5_RES_2_S5_RES_3_S5_RES_4_FailedRunCanRecoverWithLateSuccess(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app")
	workspace := schedulerWorkspace(t, f)
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=1`)
	run, _, err := m.service.RunNow(t.Context(), workspace, job, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	command, err := agent.Receive(ctx)
	if err != nil || command.ID != run.CommandID {
		t.Fatalf("wire command: %+v %v", command, err)
	}
	f.hub.Exec(t, `UPDATE workspaces SET limit_backup_gb=0 WHERE id=?`, workspace)
	f.do(t, "POST", "index/"+nameOf("rejected"), strings.NewReader("rejected"), 507)
	send := func(result []byte, expectedStatus string) {
		t.Helper()
		id := db.NewID(f.hub.Clock())
		if err := agent.Send(ctx, proto.Envelope{
			V: 1, ID: id, Re: &command.ID, Type: "command_result", Data: result,
			TS: f.hub.Clock().Now().Unix(),
		}); err != nil {
			t.Fatal(err)
		}
		ack, err := agent.Receive(ctx)
		if err != nil || ack.Type != "ack" || ack.Re == nil || *ack.Re != id {
			t.Fatalf("result acknowledgement: %+v %v", ack, err)
		}
		if expectedStatus != "" {
			got, err := backups.ReadRun(ctx, m.app.DB.Reader(), workspace, run.ID)
			if err != nil || got.Status != expectedStatus {
				t.Fatalf("expected %s, got %+v %v", expectedStatus, got, err)
			}
		}
	}
	send([]byte(`{"name":"backup.run","ok":true,"result":{"ok":false,"error":"storage refused by hub","duration_ms":9,"log_tail":"diagnostic"}}`), "failed")
	got, err := backups.ReadRun(ctx, m.app.DB.Reader(), workspace, run.ID)
	if err != nil || got.Error != "storage refused by hub: workspace storage limit reached" || got.DurationMS == nil || *got.DurationMS != 9 {
		t.Fatalf("storage refusal result: %+v %v", got, err)
	}
	snapshot := nameOf("late successful snapshot")
	uploadedSnapshot(t, f, "late successful snapshot")
	result := fmt.Appendf(nil, `{"name":"backup.run","ok":true,"result":{"ok":true,"snapshot":{"id":%q,"short_id":%q,"file":"app.dump","time":1234,"size":10},"dump_bytes":10,"added_bytes":6,"duration_ms":10}}`, snapshot, snapshot[:8])
	send(result, "success")
	send(result, "success")
	got, err = backups.ReadRun(ctx, m.app.DB.Reader(), workspace, run.ID)
	if err != nil || got.Error != "" {
		t.Fatalf("late success retained the failure: %q (%v)", got.Error, err)
	}
	if m.spy.count("backup_failed") != 1 || m.spy.count("resolved:backup_failed") != 1 {
		t.Fatal("duplicate result changed incidents")
	}
	f.hub.Exec(t, `DELETE FROM backup_jobs WHERE id=?`, job)
	send(result, "")
}

func TestS5_MAI_5_DeletesAfterWindowExpiryFailMaintenance(t *testing.T) {
	f, m := schedulerFixture(t)
	old := nameOf("expired-window")
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "snapshots/"+old, strings.NewReader("expired-window"), 200)
	f.hub.Clock().Advance(15 * 24 * time.Hour)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "db")
	workspace := schedulerWorkspace(t, f)
	id := f.hub.Read(t, `SELECT id FROM backup_repos WHERE server_id=?`, f.server)[0]["id"].(string)
	repo, _, err := m.service.MaintainNow(t.Context(), workspace, id, nil)
	if err != nil || repo.MaintCommandID == nil {
		t.Fatalf("maintenance now: %+v %v", repo, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	frame, err := agent.Receive(ctx)
	if err != nil || frame.ID != *repo.MaintCommandID {
		t.Fatalf("maintenance command %+v %v", frame, err)
	}
	// The command waited in the agent's queue behind a long backup: its deletes arrive after the 6 h window.
	f.hub.Clock().Advance(6*time.Hour + time.Minute)
	f.do(t, "DELETE", "snapshots/"+old, nil, 403)
	if m.spy.count("backup_unexpected_delete") != 1 {
		t.Fatalf("expired window delete alerts = %d", m.spy.count("backup_unexpected_delete"))
	}
	// The window outlasts the command's timeout: the sweeper gives up first (outcome_unknown) and fails the
	// maintenance. Waiting for it keeps the order fixed; the result raced the sweeper before.
	commandState := func(want string) func() bool {
		return func() bool {
			rows := f.hub.Read(t, `SELECT state FROM agent_commands WHERE id=?`, frame.ID)
			return len(rows) == 1 && rows[0]["state"] == want
		}
	}
	waitPolicy(t, commandState("outcome_unknown"))
	if m.spy.count("backup_maintenance_failed") != 1 {
		t.Fatalf("maintenance failure alerts at the timeout = %d", m.spy.count("backup_maintenance_failed"))
	}
	result := []byte(`{"name":"backup.maintain","ok":true,"result":{"ok":false,"error":"forget db: deletes refused by hub"},"error":null}`)
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.hub.Clock()), Re: &frame.ID, Type: "command_result", Data: result,
		TS: f.hub.Clock().Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	// The late result overrides outcome_unknown (S1-CMD-3) and reports the refused deletes: the maintenance
	// stays failed and its alert is raised again.
	waitPolicy(t, commandState("done"))
	got, err := backups.ReadRepo(ctx, m.app.DB.Reader(), workspace, id)
	if err != nil || got.LastMaintenanceOK == nil || *got.LastMaintenanceOK {
		t.Fatalf("maintenance after the late result: %+v %v", got.LastMaintenanceOK, err)
	}
	if m.spy.count("backup_maintenance_failed") != 2 {
		t.Fatalf("maintenance failure alerts after the late result = %d", m.spy.count("backup_maintenance_failed"))
	}
	f.do(t, "HEAD", "snapshots/"+old, nil, 200)
	if _, _, err := m.service.MaintainNow(t.Context(), workspace, id, nil); err != nil {
		t.Fatalf("the next maintenance could not repeat the cleanup: %v", err)
	}
}

// A suspended workspace runs no backups, so the slots of that time are not missed ones (S5-SCH-5). A slot missed
// before the pause, and one after it, still are.
func TestS5_SCH_5_S5_SCH_6_SuspensionMissesNoSlots(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents())
	s := h.Seed()
	expectStatus(t, s.Adm.Do("POST", "/api/watchet/w/"+s.W.Slug+"/members/self", map[string]string{"role": "developer"}, apptest.Confirm("member.self", s.W.ID)), 200, "")
	server, _ := h.Enroll(t, s.W.Slug)
	h.Clock().Advance(12 * time.Hour)
	now := h.Clock().Now().UnixMilli()
	h.Exec(t, `INSERT INTO backup_sources(id,server_id,name,type,database,created,updated) VALUES('src',?,'db','postgres','app',?,?)`, server, now, now)
	h.Exec(t, `INSERT INTO backup_jobs(id,source_id,enabled,enabled_ms,schedule_from_ms,missed_checked_ms,created,updated) VALUES('job','src',1,?,?,?,?,?)`, now, now, now, now, now)
	step := func(name string) {
		t.Helper()
		adm := h.Login(apptest.AdminEmail, apptest.Password)
		expectStatus(t, adm.Do("POST", "/api/watchet/workspaces/"+s.W.ID+"/"+name, nil, apptest.Confirm("workspace."+name, s.W.ID)), 200, "")
	}
	missed := func() any {
		t.Helper()
		runHousekeeping(t, h, "backups_missed")
		return h.Read(t, `SELECT missed_since_ms FROM backup_jobs`)[0]["missed_since_ms"]
	}
	step("suspend")
	h.Clock().Advance(76 * time.Hour)
	if since := missed(); since != nil {
		t.Fatalf("missed while suspended: %v", since)
	}
	step("resume")
	if since := missed(); since != nil {
		t.Fatalf("the resume reported a slot of the pause as missed: %v", since)
	}
	resumed := h.Clock().Now().UnixMilli()
	h.Clock().Advance(48 * time.Hour)
	if since, ok := missed().(int64); !ok || since <= resumed {
		t.Fatalf("missed after the resume = %v, want a slot after %d", since, resumed)
	}
}
