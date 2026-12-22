package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/proto"
)

type backupFixture struct {
	h                        *apptest.Hub
	seed                     apptest.Seed
	base, server, credential string
}

func newBackupFixture(t *testing.T) backupFixture {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(),
		apptest.WithEnv(map[string]string{"WATCHET_BACKUP_MIN_FREE_GB": "1"}))
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	var enrollment struct {
		Server struct{ ID string }
		Code   string `json:"enroll_code"`
	}
	assertStatus(t, s.Dev.Do("POST", base+"/servers", map[string]string{"name": "Backup server"}), 201, "").Decode(&enrollment)
	var agent struct{ Token string }
	assertStatus(t, h.Anon().Do("POST", "/api/watchet/agent/enroll", map[string]string{
		"code": enrollment.Code, "hostname": "test",
	}), 200, "").Decode(&agent)
	server := enrollment.Server.ID
	h.Exec(t, `INSERT INTO backup_repos (id,workspace_id,server_id,server_name,location,created_ms,updated)
VALUES ('repo',?,?,'Backup server','restic/'||?,1,1),
       ('archived',?,'archived-server','Archived server','restic/archived-server',1,1),
       ('foreign',?,'foreign-server','Foreign server','restic/foreign-server',1,1)`,
		s.W.ID, server, server, s.W.ID, s.W2.ID)
	h.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason='server_deleted' WHERE id IN ('archived','foreign')")
	h.Exec(t, "INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('source',?,'db','sqlite',1,1)", server)
	h.Exec(t, "INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('job','source',1,1,1)")
	return backupFixture{h, s, base + "/backups", server, agent.Token}
}

func assertStatus(t *testing.T, r *apptest.Response, status int, code string) *apptest.Response {
	t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		t.Fatalf("status = %d %s, want %d %s. Body: %s", r.Status(), r.Code(), status, code, r.Body())
	}
	return r
}

func TestS5_API_1_S5_VAL_2_WorkspaceIsolationAndLists(t *testing.T) {
	f := newBackupFixture(t)
	f.h.Exec(t, `INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,file_name,time_ms,received_ms,size_bytes)
VALUES ('archived',?,?,'db','db.sqlite',2,1,1)`, strings.Repeat("a", 64), strings.Repeat("a", 8))
	for _, path := range []string{"/sources", "/jobs", "/jobs/job", "/jobs/job/runs", "/jobs/job/snapshots", "/repos", "/repos/archived/snapshots", "/storage"} {
		assertStatus(t, f.seed.Obs.Do("GET", f.base+path, nil), 200, "")
	}
	var repos struct {
		Items []struct {
			ID         string
			ServerLive bool `json:"server_live"`
		}
		Next *string `json:"next_cursor"`
	}
	assertStatus(t, f.seed.Obs.Do("GET", f.base+"/repos?limit=1", nil), 200, "").Decode(&repos)
	if len(repos.Items) != 1 || repos.Items[0].ID != "archived" || repos.Items[0].ServerLive || repos.Next == nil {
		t.Fatalf("archive page: %+v", repos)
	}
	assertStatus(t, f.seed.Obs.Do("GET", f.base+"/repos?limit=1&cursor="+*repos.Next, nil), 200, "").Decode(&repos)
	if len(repos.Items) != 1 || repos.Items[0].ID != "repo" || !repos.Items[0].ServerLive || repos.Next != nil {
		t.Fatalf("live page: %+v", repos)
	}
	for _, path := range []string{"/repos/foreign/snapshots", "/repos/missing/snapshots", "/sources?server=foreign-server", "/jobs/missing/runs"} {
		assertStatus(t, f.seed.Obs.Do("GET", f.base+path, nil), 404, "not_found")
	}
	for _, path := range []string{"/jobs?status=no", "/jobs?status=enabled&status=disabled", "/jobs?limit=201", "/sources?cursor=ignored"} {
		assertStatus(t, f.seed.Obs.Do("GET", f.base+path, nil), 400, "bad_request")
	}
}

func TestS5_API_2_S5_API_10_S5_VAL_1_JobPatch(t *testing.T) {
	f := newBackupFixture(t)
	path := f.base + "/jobs/job"
	for _, body := range []string{`{"next_run_ms":1}`, `{"enabled":"true"}`, `{"enabled":null}`, `{"timeout_s":59}`, `{"timeout_s":21601}`, `{"timeout_s":60.5}`, `{"schedule":"0 0 * *"}`, `{"schedule":"*/30 * * * *"}`, `{"schedule":"0 0 31 * * *"}`, `{"retention":null}`, `{"retention":{"last":1,"daily":0,"weekly":0}}`, `{"retention":{"last":1,"daily":0,"weekly":0,"monthly":0,"other":0}}`, `{"retention":{"last":0,"daily":0,"weekly":0,"monthly":0}}`, `{"retention":{"last":1001,"daily":0,"weekly":0,"monthly":0}}`, `{"retention":{"last":-1,"daily":0,"weekly":0,"monthly":1}}`} {
		assertStatus(t, f.seed.Dev.Do("PATCH", path, json.RawMessage(body)), 400, "bad_request")
	}
	disabled := f.h.Read(t, "SELECT enabled,schedule_from_ms FROM backup_jobs WHERE id='job'")[0]
	if disabled["enabled"] != int64(0) || disabled["schedule_from_ms"] != int64(1) {
		t.Fatalf("invalid patch changed the job: %v", disabled)
	}
	assertStatus(t, f.seed.Dev.Do("PATCH", path, map[string]any{"enabled": true, "schedule": "0 2 * * *", "timeout_s": 60}), 200, "")
	stored := f.h.Read(t, "SELECT enabled_ms,schedule_from_ms,missed_checked_ms FROM backup_jobs WHERE id='job'")[0]
	now := f.h.Clock().Now().UnixMilli()
	if stored["enabled_ms"] != now || stored["schedule_from_ms"] != now || stored["missed_checked_ms"] != now {
		t.Fatalf("enabled state: %v", stored)
	}
	rows := f.h.Read(t, "SELECT meta FROM audit_log WHERE action='backup_job.update'")
	if len(rows) != 1 || !strings.Contains(rows[0]["meta"].(string), `"enabled":{"from":false,"to":true}`) {
		t.Fatalf("update audit: %v", rows)
	}
	f.h.Exec(t, "UPDATE backup_sources SET present=0,absent_ms=1 WHERE id='source'")
	assertStatus(t, f.seed.Dev.Do("PATCH", path, map[string]any{"enabled": false}), 200, "")
	assertStatus(t, f.seed.Dev.Do("PATCH", path, map[string]any{"enabled": true}), 409, "invalid_state")
	assertStatus(t, f.seed.Dev.Do("PATCH", path, map[string]any{"timeout_s": 21600}), 200, "")
}

func TestS5_VAL_3_JobLabel(t *testing.T) {
	f := newBackupFixture(t)
	path := f.base + "/jobs/job"
	for _, body := range []string{`{"label":null}`, `{"label":1}`, `{"label":"` + strings.Repeat("x", 81) + `"}`} {
		assertStatus(t, f.seed.Dev.Do("PATCH", path, json.RawMessage(body)), 400, "bad_request")
	}
	var job struct {
		Label *string `json:"label"`
	}
	assertStatus(t, f.seed.Dev.Do("PATCH", path, map[string]any{"label": "  Shop orders  "}), 200, "").Decode(&job)
	if job.Label == nil || *job.Label != "Shop orders" {
		t.Fatalf("patched label = %v", job.Label)
	}
	assertStatus(t, f.seed.Obs.Do("GET", path, nil), 200, "").Decode(&job)
	if job.Label == nil || *job.Label != "Shop orders" {
		t.Fatalf("read label = %v", job.Label)
	}
	rows := f.h.Read(t, "SELECT meta FROM audit_log WHERE action='backup_job.update'")
	if len(rows) != 1 || !strings.Contains(rows[0]["meta"].(string), `"label":{"from":null,"to":"Shop orders"}`) {
		t.Fatalf("label audit: %v", rows)
	}
	assertStatus(t, f.seed.Dev.Do("PATCH", path, map[string]any{"label": "  "}), 200, "").Decode(&job)
	if job.Label != nil || f.h.Read(t, "SELECT label FROM backup_jobs WHERE id='job'")[0]["label"] != nil {
		t.Fatalf("cleared label = %v", job.Label)
	}
}

func TestS5_API_3_S5_API_4_S5_DB_5_S5_OBS_1_RequestValidationAndRateLimits(t *testing.T) {
	f := newBackupFixture(t)
	for _, path := range []string{"/jobs/job/run", "/repos/repo/maintain"} {
		for _, body := range []string{`{"other":1}`, `{"request_id":""}`, `{"request_id":null}`, `{"request_id":1}`, `{"request_id":"invalid-id!"}`, `{"request_id":"` + strings.Repeat("x", 65) + `"}`} {
			assertStatus(t, f.seed.Dev.Do("POST", f.base+path, json.RawMessage(body)), 400, "bad_request")
		}
		for range 10 {
			assertStatus(t, f.seed.Dev.Do("POST", f.base+path, map[string]any{}), 503, "agent_offline")
		}
		if r := assertStatus(t, f.seed.Dev.Do("POST", f.base+path, nil), 429, "rate_limited"); r.Header("Retry-After") == "" {
			t.Fatal("missing retry delay")
		}
	}
	token := f.base + "/repos/archived/read-token"
	confirmed := apptest.Confirm("backup.read_access", "archived")
	for range 10 {
		assertStatus(t, f.seed.Dev.Do("POST", token, nil, confirmed), 201, "")
	}
	if res := assertStatus(t, f.seed.Dev.Do("POST", token, nil, confirmed), 429, "rate_limited"); res.Header("Retry-After") == "" {
		t.Fatal("missing token retry delay")
	}
	if rows := f.h.Read(t, "SELECT count(*) AS total FROM backup_read_tokens"); rows[0]["total"] != int64(10) {
		t.Fatalf("the token cap was exceeded: %v", rows)
	}
	f.h.Clock().Advance(time.Minute)
	assertStatus(t, f.seed.Dev.Do("POST", token, nil, confirmed), 201, "")
	assertStatus(t, f.seed.Dev.Do("POST", f.base+"/jobs/job/run", nil), 503, "agent_offline")
	metrics := assertStatus(t, f.seed.Mach.Do("GET", "/api/watchet/self/metrics", nil), 200, "")
	for _, limiter := range []string{"backups.run_now", "backups.maintain", "backups.read_token"} {
		if line := `watchet_ratelimit_rejected_total{limiter="` + limiter + `"} 1`; !strings.Contains(string(metrics.Body()), line) {
			t.Errorf("metrics lack %s", line)
		}
	}
}

func TestS5_API_3_S5_API_4_S5_API_10_StableCommandIDsAndAudit(t *testing.T) {
	f := newBackupFixture(t)
	agent := f.h.WireAgent(t, f.credential)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := agent.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.h.Clock()), Type: "hello", TS: f.h.Clock().Now().Unix(),
		Data: []byte(`{"agent_version":"1.2.3","protocol":{"min":1,"max":2},"host":{"hostname":"test","tz":"UTC"},"capabilities":["backup"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	if msg, err := agent.Receive(ctx); err != nil || msg.Type != "welcome" {
		t.Fatalf("agent welcome: %s %v", msg.Type, err)
	}
	for _, req := range []struct{ path, field, audit string }{
		{"/jobs/job/run", "run_id", "backup_job.run"}, {"/repos/repo/maintain", "command_id", "backup_repo.maintain"},
	} {
		body := map[string]string{"request_id": "request-1"}
		first := assertStatus(t, f.seed.Dev.Do("POST", f.base+req.path, body), 202, "")
		second := assertStatus(t, f.seed.Dev.Do("POST", f.base+req.path, body), 202, "")
		var issued map[string]string
		first.Decode(&issued)
		if issued[req.field] == "" || string(first.Body()) != string(second.Body()) {
			t.Fatalf("the retry did not reuse the first %s", req.field)
		}
		audit := f.h.Read(t, "SELECT meta FROM audit_log WHERE action=?", req.audit)
		if len(audit) != 1 || !strings.Contains(audit[0]["meta"].(string), issued[req.field]) {
			t.Fatalf("request audit: %v", audit)
		}
	}
}

func TestS5_TOK_1_S5_API_5_S5_API_6_S5_ALR_3_ConfirmedActions(t *testing.T) {
	f := newBackupFixture(t)
	cleanup := f.base + "/repos/repo/allow-large-cleanup"
	token := f.base + "/repos/archived/read-token"
	for range 2 {
		assertStatus(t, f.seed.Dev.Do("POST", cleanup, nil, apptest.Confirm("backup.allow_large_cleanup", "repo")), 200, "")
	}
	assertStatus(t, f.seed.Dev.Do("POST", cleanup, nil), 403, "confirm_required")
	assertStatus(t, f.seed.Obs.Do("POST", token, nil), 403, "forbidden")
	assertStatus(t, f.seed.Adm.Do("POST", token, nil), 403, "not_member")
	assertStatus(t, f.seed.Dev.Do("POST", token, nil), 403, "confirm_required")
	now := f.h.Clock().Now()
	options := []apptest.ReqOption{apptest.Confirm("backup.read_access", "archived")}
	for _, body := range []string{`{"as_of_ms":null}`, `{"as_of_ms":"1"}`, `{"as_of_ms":1}`, `{"as_of_ms":` + strconv.FormatInt(now.UnixMilli()+1, 10) + `}`, `{"other":1}`} {
		assertStatus(t, f.seed.Dev.Do("POST", token, json.RawMessage(body), options...), 400, "bad_request")
	}
	stamp := now.Add(-time.Hour).UnixMilli()
	req := assertStatus(t, f.seed.Dev.Do("POST", token, map[string]int64{"as_of_ms": stamp}, options...), 201, "")
	var out struct {
		Username, Token string
		Expires         int64  `json:"expires_ms"`
		AsOf            int64  `json:"as_of_ms"`
		URL             string `json:"repo_url"`
	}
	req.Decode(&out)
	if req.Header("Cache-Control") != "no-store" || !strings.HasPrefix(out.Username, "read-") || out.Token == "" ||
		out.Expires != now.Add(time.Hour).UnixMilli() || out.AsOf != stamp || !strings.HasSuffix(out.URL, "/archived-server/") {
		t.Fatal("incorrect archived read token response")
	}
	rows := f.h.Read(t, "SELECT action,meta FROM audit_log WHERE action IN ('backup_repo.allow_large_cleanup','backup_repo.read_token') ORDER BY action")
	if len(rows) != 2 || !strings.Contains(rows[1]["meta"].(string), `"as_of_ms":`) || strings.Contains(rows[1]["meta"].(string), out.Token) {
		t.Fatal("incorrect confirmed action audit")
	}
	if got := f.h.Read(t, "SELECT kind,source_name,url FROM incidents WHERE kind IN ('backup_large_cleanup_allowed','backup_read_access') ORDER BY kind"); len(got) != 2 || got[1]["source_name"] != "Archived server" || got[1]["url"] != "/w/"+f.seed.W.Slug+"/backups?repo=archived" {
		t.Fatalf("confirmed action incidents: %v", got)
	}
	if f.h.Read(t, "SELECT count(*) n FROM backup_read_tokens WHERE user_id IS NOT NULL")[0]["n"] != int64(1) {
		t.Fatal("unexpected number of session tokens")
	}
}

// A new agent token reads the repository of its server, so whoever may only manage servers cannot take one without the
// notice that a read token raises. A server without backups has nothing to read.
func TestS5_ALR_5_RotationOfAServerWithBackupsIsNoticed(t *testing.T) {
	f := newBackupFixture(t)
	notices := func() []map[string]any {
		t.Helper()
		return f.h.Read(t, "SELECT source_type,source_id,source_name,cause,url FROM incidents WHERE kind='backup_read_access'")
	}
	path := "/api/watchet/w/" + f.seed.W.Slug + "/servers/" + f.server + "/rotate-token"
	confirm := apptest.Confirm("server.rotate_token", f.server)
	assertStatus(t, f.seed.Dev.Do("POST", path, nil, confirm), 200, "")
	if rows := notices(); len(rows) != 0 {
		t.Fatalf("notice for a repository without dumps: %v", rows)
	}
	f.h.Exec(t, "UPDATE backup_repos SET initialized_ms=1 WHERE id='repo'")
	assertStatus(t, f.seed.Dev.Do("POST", path, nil, confirm), 200, "")
	rows := notices()
	if len(rows) != 1 || rows[0]["source_id"] != "repo" || rows[0]["source_name"] != "Backup server" ||
		rows[0]["url"] != "/w/"+f.seed.W.Slug+"/backups?repo=repo" ||
		!strings.HasSuffix(rows[0]["cause"].(string), " issued a new agent token for Backup server: the agent that takes it can read its backups") {
		t.Fatalf("notice for the rotation: %v", rows)
	}
}

func TestS5_API_7_S5_API_8_S5_DSH_1_S5_OBS_1_S5_WIRE_1_ProductionWiring(t *testing.T) {
	f := newBackupFixture(t)
	f.h.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=1,last_status='success',missed_since_ms=1 WHERE id='job'`)
	f.h.Exec(t, `INSERT INTO backup_runs(id,job_id,trigger,command_id,created_ms) VALUES ('run','job','manual','command',1)`)
	restic := "/api/watchet/restic/" + f.server + "/"
	cred := apptest.Header("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(f.server+":"+f.credential)))
	assertStatus(t, f.h.Anon().Do("POST", restic+"?create=true", nil, cred), 200, "")
	assertStatus(t, f.h.Anon().Do("POST", restic+"config", map[string]int{"version": 2}, cred), 200, "")
	assertStatus(t, f.h.Anon().Do("GET", restic+"config", nil, cred), 200, "")
	assertStatus(t, f.h.Anon().Do("GET", restic+"index/", nil, cred), 200, "")
	assertStatus(t, f.h.Anon().Do("DELETE", restic+"keys/"+strings.Repeat("a", 64), nil, cred), 403, "forbidden")
	var state struct {
		Used  int64 `json:"used_bytes"`
		Limit int64 `json:"limit_bytes"`
	}
	assertStatus(t, f.seed.Obs.Do("GET", f.base+"/storage", nil), 200, "").Decode(&state)
	if state.Used != 4096 || state.Limit != 20<<30 {
		t.Fatalf("storage figures: %+v", state)
	}
	hubPath := "/api/watchet/hub/backups/storage"
	assertStatus(t, f.seed.Obs.Do("GET", hubPath, nil), 403, "forbidden")
	assertStatus(t, f.seed.Adm.Do("GET", hubPath, nil), 200, "").Decode(&state)
	if state.Used != 4096 {
		t.Fatalf("hub storage: %+v", state)
	}
	f.h.Exec(t, `INSERT INTO backup_runs(id,job_id,trigger,command_id,status,created_ms,started_ms,finished_ms,error)
VALUES ('older','job','manual','older-command','failed',0,0,5,'boom')`)
	var dashboard struct {
		Backups struct {
			Jobs, OK, Failed, Missed, Running int
			Latest                            []struct {
				RunID  string `json:"run_id"`
				JobID  string `json:"job_id"`
				Name   string `json:"name"`
				Server string `json:"server"`
				Status string `json:"status"`
				At     int64  `json:"at_ms"`
			}
		}
	}
	assertStatus(t, f.seed.Obs.Do("GET", strings.TrimSuffix(f.base, "/backups")+"/dashboard/summary", nil), 200, "").Decode(&dashboard)
	b := dashboard.Backups
	if b.Jobs != 1 || b.OK != 1 || b.Failed != 0 || b.Missed != 1 || b.Running != 1 || len(b.Latest) != 2 {
		t.Fatalf("dashboard: %+v", dashboard)
	}
	if r := b.Latest[0]; r.RunID != "run" || r.JobID != "job" || r.Status != "queued" || r.At != 1 || r.Name == "" || r.Server == "" {
		t.Fatalf("dashboard latest: %+v", b.Latest)
	}
	if r := b.Latest[1]; r.RunID != "older" || r.Status != "failed" || r.At != 5 {
		t.Fatalf("dashboard latest: %+v", b.Latest)
	}
	metrics := assertStatus(t, f.seed.Mach.Do("GET", "/api/watchet/self/metrics", nil), 200, "")
	for _, sample := range []string{`watchet_backup_requests_total{op="create",result="ok"} 2`, `watchet_backup_requests_total{op="read",result="ok"} 1`, `watchet_backup_requests_total{op="list",result="ok"} 1`, `watchet_backup_requests_total{op="delete",result="refused"} 1`, `watchet_backup_storage_bytes{kind="used"} 4096`, `watchet_backup_storage_bytes{kind="trash"} 0`, `watchet_backup_uploads_in_flight 0`} {
		if !strings.Contains(string(metrics.Body()), sample) {
			t.Errorf("missing metric %s", sample)
		}
	}
}

// Run now answers 409 hub_storage_off while hub storage is off for a workspace without its own bucket (S14-HST-2).
func TestS14_HST_2_RunNowRefusedWithHubStorageOff(t *testing.T) {
	f := newBackupFixture(t)
	f.h.Exec(t, "UPDATE workspaces SET allow_hub_storage=0 WHERE id=?", f.seed.W.ID)
	assertStatus(t, f.seed.Dev.Do("POST", f.base+"/jobs/job/run", nil), 409, "hub_storage_off")
	if rows := f.h.Read(t, "SELECT count(*) AS n FROM backup_runs"); rows[0]["n"] != int64(0) {
		t.Fatalf("a refused run was stored: %v", rows)
	}
}
