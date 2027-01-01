package backups_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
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
		"kind": "bucket", "name": "Off-site copy", "endpoint": f.m.s3.URL, "bucket": "own", "prefix": "client/dumps",
		"access_key_id": s3test.AccessKey, "secret_access_key": secret,
	}
}

func (f targetFixture) propose(t *testing.T, body any, status int, code string) *apptest.Response {
	t.Helper()
	return expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target", body, apptest.Confirm("backup.target_propose", f.seed.W.ID)), status, code)
}

type targetView struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix"`
	State      string `json:"state"`
	Versioning string `json:"versioning"`
	ProposedBy string `json:"proposed_by"`
	// ProposedByID tells people of one name apart.
	ProposedByID string `json:"proposed_by_id"`
	ApprovedBy   string `json:"approved_by"`
	EffectiveMS  int64  `json:"effective_ms"`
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
	// The copy fails from before the advance, which may start the scheduler's own run; the test's run waits for it.
	if failCopy {
		f.m.s3.SetFail(func(r *http.Request) int {
			if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/keys/") {
				return http.StatusServiceUnavailable
			}
			return 0
		})
	}
	f.hub.Clock().Advance(24*time.Hour + time.Second)
	if failCopy {
		var err error
		waitPolicy(t, func() bool {
			err = f.hub.RunJob("backups_targets")
			return !errors.Is(err, jobs.ErrRunning)
		})
		if err == nil {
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
		"kind": "bucket", "endpoint": "ftp://example.com", "region": "eu west", "bucket": "A", "prefix": "../x",
		"access_key_id": "", "secret_access_key": "",
	}, 400, "validation").Body())
	for _, field := range []string{"endpoint", "region", "bucket", "prefix", "access_key_id", "secret_access_key"} {
		if !strings.Contains(invalid, `"`+field+`"`) {
			t.Fatalf("validation does not name %s: %s", field, invalid)
		}
	}
	f.propose(t, map[string]any{"kind": "hub"}, 409, "invalid_state")
	f.propose(t, f.ownBucket(s3test.SecretKey), 400, "validation")
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	puts := f.m.s3.Requests(http.MethodPut)
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target", f.ownBucket(s3test.SecretKey), apptest.Header("X-Watchet-Confirm", "forged")),
		403, "confirm_invalid")
	if f.m.s3.Requests(http.MethodPut) != puts {
		t.Fatal("a forged confirm token reached the probe")
	}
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
	if rows := f.hub.Read(t, "SELECT proposed_by FROM backup_targets"); len(rows) != 1 || rows[0]["proposed_by"] != proposed.ProposedByID {
		t.Fatalf("proposed by %v, answered %q", rows, proposed.ProposedByID)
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
	puts = f.m.s3.Requests(http.MethodPut)
	expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+proposed.ID+"/approve", nil,
		apptest.Confirm("backup.target_approve", "another")), 403, "confirm_invalid")
	if f.m.s3.Requests(http.MethodPut) != puts {
		t.Fatal("a token for another change reached the probe")
	}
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
	if link := f.m.spy.link("backup_target_review"); link != "/admin/backups" {
		t.Fatalf("the hub admins' review alert links to %q", link)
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

// A restore brings back changes that waited when the backup was made, also those cancelled since: none of them may take
// effect until a person asks for it again.
func TestS5_HK_4_RestoreHoldsDelayedChanges(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	f.do(t, "POST", "?create=true", nil, 200)
	approve := func(id string) {
		t.Helper()
		expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+id+"/approve", nil, apptest.Confirm("backup.target_approve", id)), 200, "")
	}
	var target targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&target)
	approve(target.ID)
	f.hub.Exec(t, "UPDATE backup_targets SET apply_error='copy_failed',apply_error_ms=1")
	f.hub.Exec(t, "UPDATE backup_repos SET unreadable_since_ms=1")
	f.hub.Exec(t, "INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('source',?,'db','sqlite',1,1)", f.server)
	f.hub.Exec(t, `INSERT INTO backup_jobs(id,source_id,retention_pending,retention_effective_ms,schedule_from_ms,created,updated)
		VALUES ('job','source','{"last":1,"daily":0,"weekly":0,"monthly":0}',?,1,1,1)`, f.hub.Clock().Now().Add(7*24*time.Hour).UnixMilli())
	kept := f.hub.Read(t, "SELECT retention FROM backup_jobs WHERE id='job'")[0]["retention"]
	info, err := f.m.app.SelfBackup.Create(t.Context(), "schedule")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(f.m.app.Config.DataDir, "backups", info.Name)
	var report bytes.Buffer
	if err := selfbackup.Restore(t.Context(), dir, archive, f.m.app.Keys, f.m.app.SelfBackup.RestoreHooks(), &report); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"1 approved backup storage change needs a new approval\n", "1 waiting retention reduction dropped\n",
	} {
		if !strings.Contains(report.String(), line) {
			t.Errorf("the report lacks %q: %s", line, report.String())
		}
	}
	if err := db.Inspect(t.Context(), filepath.Join(dir, "watchet.db"), func(ctx context.Context, q db.Querier) error {
		var n int
		for name, query := range map[string]string{
			"storage change": `SELECT count(*) FROM backup_targets WHERE state='proposed' AND approved_by IS NULL AND approved_ms IS NULL
				AND effective_ms IS NULL AND secret_key IS NOT NULL AND apply_error='' AND apply_error_ms IS NULL`,
			"repository": "SELECT count(*) FROM backup_repos WHERE unreadable_since_ms IS NULL",
			"retention": `SELECT count(*) FROM backup_jobs WHERE retention_pending IS NULL AND retention_effective_ms IS NULL
				AND retention='` + kept.(string) + `'`,
		} {
			if err := q.QueryRowContext(ctx, query).Scan(&n); err != nil {
				return err
			}
			if n != 1 {
				t.Errorf("%s: %d rows as expected, want 1", name, n)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS14_TGT_8_S14_STO_9_WorkspacePurgeForgetsBucketKeys(t *testing.T) {
	f := newTargetFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "keys/"+nameOf("key"), strings.NewReader("key"), 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var proposed targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&proposed)
	f.approveAndApply(t, proposed.ID, false)
	repo := fixtureRepo(t, f.storageFixture)
	if _, err := f.m.storage.ListTrash(t.Context(), repo); err == nil || !strings.Contains(err.Error(), "own bucket") {
		t.Fatalf("trash list of a workspace bucket = %v", err)
	}
	var pending targetView
	f.propose(t, map[string]any{"kind": "hub"}, 201, "").Decode(&pending)
	f.hub.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason='server_deleted' WHERE archived_ms IS NULL")
	if err := f.m.storage.PurgeWorkspace(t.Context(), f.seed.W.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.hub.Read(t, "SELECT count(*) n FROM backup_targets WHERE secret_key IS NOT NULL")[0]["n"]; n != int64(0) {
		t.Fatalf("%v targets kept their secret key", n)
	}
	if rows := f.hub.Read(t, "SELECT state FROM backup_targets WHERE id=?", pending.ID); rows[0]["state"] != "cancelled" {
		t.Fatalf("a pending change survived the purge: %v", rows)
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

// The workspace turns versioning on, then off again, in its own bucket (S14-HUB-4).
func TestS14_HUB_4_VersioningOfAWorkspaceBucketIsNoticed(t *testing.T) {
	f := newTargetFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var change targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&change)
	f.approveAndApply(t, change.ID, false)
	old := nameOf("before")
	f.do(t, "POST", "data/"+old, strings.NewReader("before"), 200)
	check := func(versioning string) {
		t.Helper()
		runHousekeeping(t, f.hub, "backups_reconcile")
		if got := f.hub.Read(t, "SELECT versioning FROM backup_targets WHERE id=?", change.ID)[0]["versioning"]; got != versioning {
			t.Fatalf("versioning = %q, want %q", got, versioning)
		}
		for name, want := range map[string]string{"config": "config one", "data/" + old: "before"} {
			if raw, _ := f.do(t, "GET", name, nil, 200); string(raw) != want {
				t.Fatalf("%s = %q", name, raw)
			}
		}
	}
	check("")
	f.m.s3.SetVersioning("own", "Enabled")
	for _, refused := range []string{"versionId", "versions"} {
		f.m.s3.SetFail(func(r *http.Request) int {
			if strings.HasPrefix(r.URL.Path, "/own") && r.URL.Query().Has(refused) {
				return http.StatusForbidden
			}
			return 0
		})
		check("")
	}
	f.m.s3.SetFail(nil)
	check("Enabled")
	f.m.s3.SetVersioning("own", "Suspended")
	check("Enabled")
}

// The change is the proposer's: without them, or without their right to it, nobody stands behind the new storage.
func TestS14_TGT_3_ProposerMustStillManageBackups(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var change targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&change)
	approve := func(status int, code string) {
		t.Helper()
		expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+change.ID+"/approve", nil,
			apptest.Confirm("backup.target_approve", change.ID)), status, code)
	}
	const member = " WHERE workspace_id=? AND user_id=(SELECT id FROM users WHERE email='dev@test.local')"
	f.hub.Exec(t, "UPDATE users SET disabled=1 WHERE email='dev@test.local'")
	approve(409, "proposer_left")
	f.hub.Exec(t, "UPDATE users SET disabled=0 WHERE email='dev@test.local'")
	f.hub.Exec(t, `UPDATE workspace_members SET permissions='["backups.restore"]'`+member, f.seed.W.ID)
	approve(409, "proposer_left")
	f.hub.Exec(t, "UPDATE users SET is_admin=1 WHERE email='dev@test.local'")
	approve(409, "proposer_left")
	f.hub.Exec(t, `UPDATE workspace_members SET permissions='["backups.manage"]'`+member, f.seed.W.ID)
	approve(200, "")
}

// approveDue approves a change and makes it due without moving the clock: an advance would let the scheduler start an
// apply of its own, racing the test's run for the copy hook.
func (f targetFixture) approveDue(t *testing.T, id string) {
	t.Helper()
	expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+id+"/approve", nil,
		apptest.Confirm("backup.target_approve", id)), 200, "")
	f.hub.Exec(t, "UPDATE backup_targets SET effective_ms=? WHERE id=?", f.hub.Clock().Now().UnixMilli(), id)
}

// duringKeyCopy runs fn once, while the apply job copies the first key into the workspace bucket.
func (f targetFixture) duringKeyCopy(fn func()) {
	var once sync.Once
	f.m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/keys/") {
			once.Do(fn)
		}
		return 0
	})
}

// A change cancelled, or a server's first repository created, while the apply copies keys stops that apply: its
// write commits nothing, and the next run plans again (S14-TGT-4, S14-TGT-5).
func TestS14_TGT_4_S14_TGT_5_ChangesDuringTheCopyStopTheApply(t *testing.T) {
	f := newTargetFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "keys/"+nameOf("key"), strings.NewReader("key"), 200)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var cancelled, applied targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&cancelled)
	f.approveDue(t, cancelled.ID)
	var status atomic.Int64
	f.duringKeyCopy(func() { status.Store(int64(f.seed.Dev.Do("POST", f.base+"/target/cancel", nil).Status())) })
	runHousekeeping(t, f.hub, "backups_targets")
	f.m.s3.SetFail(nil)
	if status.Load() != http.StatusOK {
		t.Fatalf("cancel during the copy = %d", status.Load())
	}
	if rows := f.hub.Read(t, "SELECT state FROM backup_targets"); len(rows) != 1 || rows[0]["state"] != "cancelled" {
		t.Fatalf("targets after a cancel during the copy = %v", rows)
	}
	if rows := f.hub.Read(t, "SELECT archived_ms FROM backup_repos"); len(rows) != 1 || rows[0]["archived_ms"] != nil {
		t.Fatalf("a cancelled change switched repositories: %v", rows)
	}

	g := f.storageFixture
	g.server, g.token = f.hub.Enroll(t, f.seed.W.Slug)
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&applied)
	f.approveDue(t, applied.ID)
	f.duringKeyCopy(func() {
		req, err := g.request(context.Background(), "POST", "?create=true", nil)
		if err == nil {
			var res *http.Response
			if res, err = g.client.Do(req); err == nil {
				status.Store(int64(res.StatusCode))
				res.Body.Close()
			}
		}
	})
	runHousekeeping(t, f.hub, "backups_targets")
	f.m.s3.SetFail(nil)
	if status.Load() != http.StatusOK {
		t.Fatalf("a new repository during the copy = %d", status.Load())
	}
	if rows := f.hub.Read(t, "SELECT state FROM backup_targets WHERE id=?", applied.ID); rows[0]["state"] != "approved" {
		t.Fatalf("an apply with a stale plan committed: %v", rows)
	}
	runHousekeeping(t, f.hub, "backups_targets")
	rows := f.hub.Read(t, "SELECT count(*) n, sum(archived_ms IS NOT NULL) frozen, sum(target_id IS NOT NULL) moved FROM backup_repos")
	if rows[0]["n"] != int64(4) || rows[0]["frozen"] != int64(2) || rows[0]["moved"] != int64(2) {
		t.Fatalf("repositories after the next run = %v", rows)
	}
}

// A bucket whose default retention locks every version passes the probe, its version left to expire; an endpoint
// longer than the column takes is a validation error (S14-TGT-1, S14-TGT-2).
func TestS14_TGT_1_S14_TGT_2_LockedBucketAndLongEndpoint(t *testing.T) {
	f := newTargetFixture(t)
	f.m.s3.AddBucket("locked", "Enabled", &s3.LockConfig{Enabled: true, Mode: "COMPLIANCE", Days: 1})
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	long := f.ownBucket(s3test.SecretKey)
	long["endpoint"] = "https://" + strings.Repeat("a", 290) + ".example.com"
	if body := string(f.propose(t, long, 400, "validation").Body()); !strings.Contains(body, `"endpoint"`) {
		t.Fatalf("a long endpoint = %s", body)
	}
	locked := f.ownBucket(s3test.SecretKey)
	locked["bucket"] = "locked"
	var proposed targetView
	f.propose(t, locked, 201, "").Decode(&proposed)
	if proposed.Versioning != "Enabled" {
		t.Fatalf("proposed = %+v", proposed)
	}
	versions := f.m.s3.Versions("locked", "")
	for _, version := range versions {
		if _, ok := f.m.s3.Current("locked", version.Key); ok {
			t.Fatalf("the probe object is still current: %s", version.Key)
		}
	}
	if len(versions) != 2 {
		t.Fatalf("the probe left %d versions, want the locked one and a delete marker", len(versions))
	}
}

// Users with two-factor sign-in on give an authenticator code to propose and to approve a change; the check before
// the probe binds the token to the same two-factor state as the write that burns it (S14-TGT-2, S14-TGT-3).
func TestS14_TGT_2_S14_TGT_3_TwoFactorUsersGiveACode(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	devSecret, _ := f.hub.EnableTOTP(f.seed.Dev)
	admSecret, _ := f.hub.EnableTOTP(f.seed.Adm)
	withoutCode := func(c *apptest.Client, action, target string) {
		t.Helper()
		expectStatus(t, c.Do("POST", "/api/watchet/auth/confirm", map[string]string{
			"password": apptest.Password, "action": action, "target": target,
		}), 403, "totp_code_required")
	}
	withoutCode(f.seed.Dev, "backup.target_propose", f.seed.W.ID)
	var proposed targetView
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target", f.ownBucket(s3test.SecretKey),
		apptest.ConfirmTOTP("backup.target_propose", f.seed.W.ID, devSecret)), 201, "").Decode(&proposed)
	withoutCode(f.seed.Adm, "backup.target_approve", proposed.ID)
	expectStatus(t, f.seed.Adm.Do("POST", "/api/watchet/hub/backups/targets/"+proposed.ID+"/approve", nil,
		apptest.ConfirmTOTP("backup.target_approve", proposed.ID, admSecret)), 200, "")
}

// A maintenance window opened while the apply copies keys stops that apply: the write checks maintenance on the
// repositories it reads itself, not on those the run planned from (S14-TGT-5).
func TestS14_TGT_5_MaintenanceDuringTheCopyStopsTheApply(t *testing.T) {
	f := newTargetFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "keys/"+nameOf("key"), strings.NewReader("key"), 200)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var proposed targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&proposed)
	f.approveDue(t, proposed.ID)
	opened := f.hub.Clock().Now().UnixMilli()
	f.duringKeyCopy(func() {
		f.hub.Exec(t, "UPDATE backup_repos SET window_command_id='maintenance',window_open_ms=? WHERE archived_ms IS NULL", opened)
	})
	runHousekeeping(t, f.hub, "backups_targets")
	f.m.s3.SetFail(nil)
	if rows := f.hub.Read(t, "SELECT state FROM backup_targets WHERE id=?", proposed.ID); rows[0]["state"] != "approved" {
		t.Fatalf("an apply during maintenance committed: %v", rows)
	}
	if rows := f.hub.Read(t, "SELECT archived_ms FROM backup_repos"); len(rows) != 1 || rows[0]["archived_ms"] != nil {
		t.Fatalf("an apply during maintenance switched repositories: %v", rows)
	}
}

// A key that may read and list only current objects fails the probe of a bucket with versioning: the repository's
// reads pin the version and its scans list versions (S14-TGT-2).
func TestS14_TGT_2_VersionedBucketNeedsVersionReads(t *testing.T) {
	f := newTargetFixture(t)
	f.m.s3.AddBucket("versioned", "Enabled", nil)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	body := f.ownBucket(s3test.SecretKey)
	body["bucket"] = "versioned"
	for name, denied := range map[string]func(*http.Request) bool{
		"version read": func(r *http.Request) bool { return r.Method != http.MethodDelete && r.URL.Query().Has("versionId") },
		"version list": func(r *http.Request) bool { return r.URL.Query().Has("versions") },
	} {
		f.m.s3.SetFail(func(r *http.Request) int {
			if denied(r) {
				return http.StatusForbidden
			}
			return 0
		})
		if failed := string(f.propose(t, body, 422, "probe_failed").Body()); !strings.Contains(failed, `"versions"`) {
			t.Fatalf("%s denied: probe failure = %s", name, failed)
		}
	}
	f.m.s3.SetFail(nil)
	var proposed targetView
	f.propose(t, body, 201, "").Decode(&proposed)
	if proposed.Versioning != "Enabled" {
		t.Fatalf("proposed = %+v", proposed)
	}
}

// A probe that fails after its put still removes the probe object: the hub never cleans a workspace's bucket
// (S14-TGT-2).
func TestS14_TGT_2_FailedProbeLeavesNoObject(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	for _, step := range []string{"read", "list"} {
		f.m.s3.SetFail(func(r *http.Request) int {
			read := r.Method == http.MethodGet && strings.Contains(r.URL.Path, "watchet-probe-")
			if step == "read" && read || step == "list" && r.URL.Query().Has("list-type") {
				return http.StatusForbidden
			}
			return 0
		})
		if failed := string(f.propose(t, f.ownBucket(s3test.SecretKey), 422, "probe_failed").Body()); !strings.Contains(failed, `"`+step+`"`) {
			t.Fatalf("probe failure = %s", failed)
		}
		f.m.s3.SetFail(nil)
		if versions := f.m.s3.Versions("own", ""); len(versions) != 0 {
			t.Fatalf("a probe failed at %s left %+v", step, versions)
		}
	}
}

// A bucket that names a version id for every object without keeping versions, as Cloudflare R2 does, passes the
// probe and serves the repository: the hub sends version ids only to a bucket with versioning on (S14-TGT-2,
// S14-STO-1).
func TestS14_TGT_2_S14_STO_1_BucketThatNamesVersionsWithoutVersioning(t *testing.T) {
	f := newTargetFixture(t)
	f.m.s3.AddUnversionedBucket("plain")
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "keys/"+nameOf("key"), strings.NewReader("key"), 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	body := f.ownBucket(s3test.SecretKey)
	body["bucket"] = "plain"
	var proposed targetView
	f.propose(t, body, 201, "").Decode(&proposed)
	if proposed.Versioning != "" {
		t.Fatalf("proposed = %+v", proposed)
	}
	if versions := f.m.s3.Versions("plain", ""); len(versions) != 0 {
		t.Fatalf("the probe left %+v", versions)
	}
	f.approveAndApply(t, proposed.ID, false)
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != "config" {
		t.Fatalf("config from the bucket = %q", raw)
	}
	pack, lock := nameOf("pack"), nameOf("lock")
	f.do(t, "POST", "data/"+pack, strings.NewReader("pack"), 200)
	if raw, _ := f.do(t, "GET", "data/"+pack, nil, 200); string(raw) != "pack" {
		t.Fatalf("a dump from the bucket = %q", raw)
	}
	f.do(t, "POST", "locks/"+lock, strings.NewReader("lock"), 200)
	f.do(t, "DELETE", "locks/"+lock, nil, 200)
	for _, object := range f.m.s3.Versions("plain", "") {
		if strings.Contains(object.Key, "/locks/") {
			t.Fatalf("the removed lock stayed: %s", object.Key)
		}
	}
}

// A key that may not read the bucket's versioning state, as a token scoped to one bucket's objects, passes the probe:
// the repository works as without versioning and the state shows as unknown (S14-TGT-2, owner 2026-12-21).
func TestS14_TGT_2_UnreadableVersioningWorksWithoutVersions(t *testing.T) {
	f := newTargetFixture(t)
	f.m.s3.AddBucket("versioned", "Enabled", nil)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	f.m.s3.SetFail(func(r *http.Request) int {
		if r.URL.Query().Has("versioning") {
			return http.StatusForbidden
		}
		return 0
	})
	body := f.ownBucket(s3test.SecretKey)
	body["bucket"] = "versioned"
	var proposed targetView
	f.propose(t, body, 201, "").Decode(&proposed)
	if proposed.Versioning != "Unknown" {
		t.Fatalf("proposed = %+v", proposed)
	}
	if versions := f.m.s3.Versions("versioned", ""); len(versions) != 0 {
		t.Fatalf("the probe left %+v", versions)
	}
}

// A workspace's own bucket has a name of 1 to 60 characters that its notifications use instead of the address
// (S14-TGT-9); only members who manage backups see where the bucket is and with which key (S14-TGT-10).
func TestS14_TGT_9_S14_TGT_10_BucketNameAndDetails(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	for _, name := range []string{"", "   ", strings.Repeat("я", 61), "tab\tname", "rtl\u202eoverride"} {
		body := f.ownBucket(s3test.SecretKey)
		body["name"] = name
		if failed := string(f.propose(t, body, 400, "validation").Body()); !strings.Contains(failed, `"name"`) {
			t.Fatalf("name %q: %s", name, failed)
		}
	}
	body := f.ownBucket(s3test.SecretKey)
	body["name"] = " " + strings.Repeat("я", 60) + " "
	var proposed targetView
	f.propose(t, body, 201, "").Decode(&proposed)
	if proposed.Name != strings.Repeat("я", 60) {
		t.Fatalf("proposed name = %q", proposed.Name)
	}
	if reason := f.m.spy.reason("backup_target_proposed"); !strings.Contains(reason, proposed.Name) ||
		strings.Contains(reason, f.m.s3.URL) {
		t.Fatalf("the workspace notification = %q", reason)
	}
	if reason := f.m.spy.reason("backup_target_review"); !strings.Contains(reason, proposed.Name) ||
		!strings.Contains(reason, f.m.s3.URL) {
		t.Fatalf("the hub admins' review alert = %q", reason)
	}
	audit := expectStatus(t, f.seed.Obs.Do("GET", strings.TrimSuffix(f.base, "/backups")+"/audit?action=backup_target.", nil), 200, "")
	if body := string(audit.Body()); !strings.Contains(body, "backup_target.propose") || strings.Contains(body, f.m.s3.URL) {
		t.Fatalf("the workspace audit log shows the address: %s", body)
	}
	var manager, observer struct{ Pending map[string]any }
	expectStatus(t, f.seed.Dev.Do("GET", f.base+"/target", nil), 200, "").Decode(&manager)
	expectStatus(t, f.seed.Obs.Do("GET", f.base+"/target", nil), 200, "").Decode(&observer)
	for _, field := range []string{"endpoint", "region", "bucket", "prefix", "access_key_id"} {
		if manager.Pending[field] == "" || observer.Pending[field] != "" {
			t.Fatalf("%s: manager %v, observer %v", field, manager.Pending[field], observer.Pending[field])
		}
	}
	if observer.Pending["name"] != proposed.Name || observer.Pending["path_style"] != false || manager.Pending["path_style"] != true {
		t.Fatalf("observer sees %v", observer.Pending)
	}
}
