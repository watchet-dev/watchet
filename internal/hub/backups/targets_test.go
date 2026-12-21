package backups_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

type targetFixture struct {
	storageFixture
	m    *bucketModule
	base string
}

// newTargetFixture has the hub bucket "hub" and a workspace bucket "own" without versioning on one S3 server.
func newTargetFixture(t *testing.T) targetFixture {
	t.Helper()
	f, m := newBucketFixture(t, "hub", "Enabled", nil)
	m.s3.AddBucket("own", "", nil)
	return targetFixture{f, m, "/api/watchet/w/" + f.seed.W.Slug + "/backups"}
}

func expectStatus(t *testing.T, r *apptest.Response, status int, code string) *apptest.Response {
	t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		t.Fatalf("status = %d %s, want %d %s. Body: %s", r.Status(), r.Code(), status, code, r.Body())
	}
	return r
}

func (f targetFixture) ownBucket(secret string) map[string]any {
	return map[string]any{
		"kind": "bucket", "endpoint": f.m.s3.URL, "bucket": "own", "prefix": "client/dumps",
		"access_key_id": s3test.AccessKey, "secret_access_key": secret,
	}
}

func (f targetFixture) propose(t *testing.T, body any, status int, code string) *apptest.Response {
	t.Helper()
	return expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target", body, apptest.Confirm("backup.target_propose", f.seed.W.ID)), status, code)
}

type targetView struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Prefix      string `json:"prefix"`
	State       string `json:"state"`
	Versioning  string `json:"versioning"`
	ProposedBy  string `json:"proposed_by"`
	ApprovedBy  string `json:"approved_by"`
	EffectiveMS int64  `json:"effective_ms"`
}

// approveAndApply approves the change as the hub admin and runs the apply job twice once it is due (S14-TGT-3,
// S14-TGT-5); failCopy first runs it while the bucket refuses the copies of keys.
func (f targetFixture) approveAndApply(t *testing.T, id string, failCopy bool) {
	t.Helper()
	path := "/api/watchet/hub/backups/targets/" + id + "/approve"
	var approved targetView
	expectStatus(t, f.seed.Adm.Do("POST", path, nil, apptest.Confirm("backup.target_approve", id)), 200, "").Decode(&approved)
	if approved.State != "approved" || approved.EffectiveMS != f.hub.Clock().Now().Add(24*time.Hour).UnixMilli() || approved.ApprovedBy == "" {
		t.Fatalf("approved = %+v", approved)
	}
	expectStatus(t, f.seed.Adm.Do("POST", path, nil, apptest.Confirm("backup.target_approve", id)), 409, "invalid_state")
	runHousekeeping(t, f.hub, "backups_targets")
	if rows := f.hub.Read(t, "SELECT state FROM backup_targets WHERE id=?", id); rows[0]["state"] != "approved" {
		t.Fatalf("a change applied before it took effect: %v", rows)
	}
	f.hub.Clock().Advance(24*time.Hour + time.Second)
	if failCopy {
		f.m.s3.SetFail(func(r *http.Request) int {
			if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/keys/") {
				return http.StatusServiceUnavailable
			}
			return 0
		})
		if err := f.hub.RunJob("backups_targets"); err == nil {
			t.Fatal("a failed copy did not fail the apply run")
		}
		f.m.s3.SetFail(nil)
		if rows := f.hub.Read(t, "SELECT state FROM backup_targets WHERE id=?", id); rows[0]["state"] != "approved" {
			t.Fatalf("a failed copy changed the target: %v", rows)
		}
	}
	for range 2 {
		runHousekeeping(t, f.hub, "backups_targets")
	}
	if rows := f.hub.Read(t, "SELECT state,applied_ms FROM backup_targets WHERE id=?", id); rows[0]["state"] != "active" || rows[0]["applied_ms"] == nil {
		t.Fatalf("applied target = %v", rows)
	}
}

type repoView struct {
	ID       string  `json:"id"`
	Target   string  `json:"target"`
	TargetID *string `json:"target_id"`
	Storage  string  `json:"storage"`
	Location string  `json:"location"`
	Frozen   bool    `json:"frozen"`
	Moving   bool    `json:"moving"`
}

func (f targetFixture) repos(t *testing.T) map[string]repoView {
	t.Helper()
	var list struct{ Items []repoView }
	expectStatus(t, f.seed.Dev.Do("GET", f.base+"/repos", nil), 200, "").Decode(&list)
	out := map[string]repoView{}
	for _, repo := range list.Items {
		out[repo.ID] = repo
	}
	return out
}

func TestS14_TGT_1_S14_TGT_2_S14_TGT_3_S14_TGT_5_S14_TGT_6_S14_TGT_7_S14_API_1_S14_API_2_S14_API_3_S14_API_5_S14_ALR_1_TargetRoundTrip(t *testing.T) {
	f := newTargetFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	key := nameOf("key")
	f.do(t, "POST", "keys/"+key, strings.NewReader("key"), 200)
	hubRepo := fixtureRepo(t, f.storageFixture)
	var targets struct{ Current, Pending *targetView }
	expectStatus(t, f.seed.Obs.Do("GET", f.base+"/target", nil), 200, "").Decode(&targets)
	if targets.Current != nil || targets.Pending != nil {
		t.Fatalf("initial targets = %+v", targets)
	}
	expectStatus(t, f.seed.Obs.Do("POST", f.base+"/target", f.ownBucket(s3test.SecretKey)), 403, "forbidden")
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target", f.ownBucket(s3test.SecretKey)), 403, "confirm_required")
	invalid := string(f.propose(t, map[string]any{
		"kind": "bucket", "endpoint": "ftp://example.com", "bucket": "A", "prefix": "../x", "access_key_id": "", "secret_access_key": "",
	}, 400, "validation").Body())
	for _, field := range []string{"endpoint", "bucket", "prefix", "access_key_id", "secret_access_key"} {
		if !strings.Contains(invalid, `"`+field+`"`) {
			t.Fatalf("validation does not name %s: %s", field, invalid)
		}
	}
	f.propose(t, map[string]any{"kind": "hub"}, 409, "invalid_state")
	f.propose(t, f.ownBucket(s3test.SecretKey), 400, "validation")
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	failed := string(f.propose(t, f.ownBucket("wrong-secret"), 422, "probe_failed").Body())
	if !strings.Contains(failed, `"put"`) || strings.Contains(failed, "wrong-secret") {
		t.Fatalf("probe failure = %s", failed)
	}
	response := f.propose(t, f.ownBucket(s3test.SecretKey), 201, "")
	var proposed targetView
	response.Decode(&proposed)
	if proposed.Kind != "bucket" || proposed.Prefix != "client/dumps/" || proposed.State != "proposed" || proposed.Versioning != "" ||
		proposed.ProposedBy == "" || strings.Contains(string(response.Body()), s3test.SecretKey) {
		t.Fatalf("proposed = %s", response.Body())
	}
	if versions := f.m.s3.Versions("own", ""); len(versions) != 0 {
		t.Fatalf("the probe left %d objects", len(versions))
	}
	if rows := f.hub.Read(t, "SELECT secret_key FROM backup_targets"); len(rows) != 1 || rows[0]["secret_key"] == nil ||
		strings.Contains(fmt.Sprint(rows[0]["secret_key"]), s3test.SecretKey) {
		t.Fatal("the secret key is not sealed")
	}
	f.propose(t, f.ownBucket(s3test.SecretKey), 409, "invalid_state")
	expectStatus(t, f.seed.Obs.Do("GET", f.base+"/target", nil), 200, "").Decode(&targets)
	if targets.Current != nil || targets.Pending == nil || targets.Pending.ID != proposed.ID {
		t.Fatalf("pending targets = %+v", targets)
	}
	var pending []struct {
		ID            string `json:"id"`
		WorkspaceSlug string `json:"workspace_slug"`
	}
	expectStatus(t, f.seed.Dev.Do("GET", "/api/watchet/hub/backups/targets", nil), 403, "")
	expectStatus(t, f.seed.Adm.Do("GET", "/api/watchet/hub/backups/targets", nil), 200, "").Decode(&pending)
	if len(pending) != 1 || pending[0].ID != proposed.ID || pending[0].WorkspaceSlug != f.seed.W.Slug {
		t.Fatalf("admin pending list = %+v", pending)
	}
	expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+proposed.ID+"/approve", nil), 403, "confirm_required")
	f.approveAndApply(t, proposed.ID, true)
	repos := f.repos(t)
	if len(repos) != 2 {
		t.Fatalf("repositories after the change = %+v", repos)
	}
	frozen := repos[hubRepo]
	if !frozen.Frozen || frozen.Target != "hub" || frozen.Storage != "bucket" {
		t.Fatalf("old repository = %+v", frozen)
	}
	var current repoView
	for id, repo := range repos {
		if id != hubRepo {
			current = repo
		}
	}
	if current.Frozen || current.Target != "bucket" || current.TargetID == nil || *current.TargetID != proposed.ID ||
		current.Storage != "bucket" || current.Location != current.ID {
		t.Fatalf("new repository = %+v", current)
	}
	prefix := "client/dumps/" + current.ID + "/"
	for _, object := range f.m.s3.Versions("own", "") {
		if !strings.HasPrefix(object.Key, prefix) {
			t.Fatalf("a retried copy left %s behind", object.Key)
		}
	}
	for path, content := range map[string]string{"config": "config", "keys/" + key: "key"} {
		if object, ok := f.m.s3.Current("own", prefix+path); !ok || string(object.Data) != content {
			t.Fatalf("seeded %s = %q, %t", path, object.Data, ok)
		}
	}
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != "config" {
		t.Fatalf("config through the new target = %q", raw)
	}
	pack := nameOf("pack")
	f.do(t, "POST", "data/"+pack, strings.NewReader("pack"), 200)
	if _, ok := f.m.s3.Current("own", prefix+dataPath(pack)); !ok {
		t.Fatal("a new dump did not go to the workspace bucket")
	}
	if _, ok := f.m.s3.Current("hub", f.m.key(f.storageFixture, dataPath(pack))); ok {
		t.Fatal("a new dump went to the frozen repository")
	}
	expectStatus(t, f.seed.Obs.Do("GET", f.base+"/target", nil), 200, "").Decode(&targets)
	if targets.Current == nil || targets.Current.ID != proposed.ID || targets.Pending != nil {
		t.Fatalf("targets after apply = %+v", targets)
	}
	g := f.storageFixture
	g.server, g.token = f.hub.Enroll(t, f.seed.W.Slug)
	g.do(t, "POST", "?create=true", nil, 200)
	second := fixtureRepo(t, g)
	if rows := f.hub.Read(t, "SELECT target_id,location FROM backup_repos WHERE id=?", second); rows[0]["target_id"] != proposed.ID ||
		rows[0]["location"] != second {
		t.Fatalf("a new server's repository = %v", rows)
	}
	var back targetView
	f.propose(t, map[string]any{"kind": "hub"}, 201, "").Decode(&back)
	f.approveAndApply(t, back.ID, false)
	repos = f.repos(t)
	if len(repos) != 4 || repos[hubRepo].Frozen || !repos[current.ID].Frozen || !repos[second].Frozen {
		t.Fatalf("repositories after the return = %+v", repos)
	}
	if raw, _ := f.do(t, "GET", "keys/"+key, nil, 200); string(raw) != "key" {
		t.Fatalf("key through the reused repository = %q", raw)
	}
	kinds := map[string]int{}
	for _, kind := range []string{"backup_target_proposed", "backup_target_review", "backup_target_approved", "backup_target_applied"} {
		kinds[kind] = f.m.spy.count(kind)
	}
	for kind, n := range kinds {
		if n != 2 {
			t.Fatalf("target alerts = %v, %s", kinds, kind)
		}
	}
	if n := f.m.spy.count("resolved:backup_repo"); n != 3 {
		t.Fatalf("frozen repositories resolved alerts %d times", n)
	}
	if n := f.hub.Read(t, "SELECT count(*) n FROM audit_log WHERE action LIKE 'backup_target.%'")[0]["n"]; n != int64(6) {
		t.Fatalf("target audit rows = %v", n)
	}
}

func TestS14_TGT_4_S14_API_4_CancelForgetsTheSecret(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var first, second, cancelled targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&first)
	expectStatus(t, f.seed.Obs.Do("POST", f.base+"/target/cancel", nil), 403, "forbidden")
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/cancel", nil), 200, "").Decode(&cancelled)
	if cancelled.ID != first.ID || cancelled.State != "cancelled" {
		t.Fatalf("cancelled = %+v", cancelled)
	}
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/cancel", nil), 409, "invalid_state")
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&second)
	expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+second.ID+"/approve", nil,
		apptest.Confirm("backup.target_approve", second.ID)), 200, "")
	expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+second.ID+"/cancel", nil), 200, "")
	expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+second.ID+"/cancel", nil), 409, "invalid_state")
	rows := f.hub.Read(t, "SELECT state,secret_key,cancelled_by FROM backup_targets")
	if len(rows) != 2 {
		t.Fatalf("targets = %v", rows)
	}
	for _, row := range rows {
		if row["state"] != "cancelled" || row["secret_key"] != nil || row["cancelled_by"] == nil {
			t.Fatalf("cancelled target = %v", row)
		}
	}
	f.hub.Clock().Advance(25 * time.Hour)
	runHousekeeping(t, f.hub, "backups_targets")
	if n := f.hub.Read(t, "SELECT count(*) n FROM backup_targets WHERE state='active'")[0]["n"]; n != int64(0) {
		t.Fatal("a cancelled change was applied")
	}
	if n := f.m.spy.count("backup_target_cancelled"); n != 2 {
		t.Fatalf("cancel alerts = %d", n)
	}
}

func TestS14_TGT_8_S14_STO_9_WorkspacePurgeForgetsBucketKeys(t *testing.T) {
	f := newTargetFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var proposed targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&proposed)
	f.approveAndApply(t, proposed.ID, false)
	repo := fixtureRepo(t, f.storageFixture)
	if _, err := f.m.storage.ListTrash(t.Context(), repo); err == nil || !strings.Contains(err.Error(), "own bucket") {
		t.Fatalf("trash list of a workspace bucket = %v", err)
	}
	f.hub.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason='server_deleted' WHERE archived_ms IS NULL")
	if err := f.m.storage.PurgeWorkspace(t.Context(), f.seed.W.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.hub.Read(t, "SELECT count(*) n FROM backup_targets WHERE secret_key IS NOT NULL")[0]["n"]; n != int64(0) {
		t.Fatalf("%v targets kept their secret key", n)
	}
	runHousekeeping(t, f.hub, "backups_reconcile")
	f.hub.AwaitHourlyMetrics(t)
	runHousekeeping(t, f.hub, "maintenance_hourly")
	if err := f.m.storage.PurgeRepository(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.m.s3.Current("own", "client/dumps/"+repo+"/config"); !ok {
		t.Fatal("purge deleted the workspace's own bucket content")
	}
}
