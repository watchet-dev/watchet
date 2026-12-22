package backups_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

type applyView struct {
	Current, Pending *struct {
		ID           string `json:"id"`
		AccessKeyID  string `json:"access_key_id"`
		ApplyError   string `json:"apply_error"`
		ApplyErrorMS *int64 `json:"apply_error_ms"`
	}
	SetupServers []string `json:"setup_servers"`
}

func (f targetFixture) view(t *testing.T, c *apptest.Client) applyView {
	t.Helper()
	var v applyView
	expectStatus(t, c.Do("GET", f.base+"/target", nil), 200, "").Decode(&v)
	return v
}

// newOwnBucketFixture is a workspace on its own bucket "own" with an initialized repository, and a second bucket
// "next" to move to.
func newOwnBucketFixture(t *testing.T) (targetFixture, string) {
	t.Helper()
	f := newTargetFixture(t)
	f.m.s3.AddBucket("next", "", nil)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	f.initialize(t, f.storageFixture, "one")
	var own targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&own)
	f.approveDue(t, own.ID)
	runHousekeeping(t, f.hub, "backups_targets")
	return f, own.ID
}

// initialize stores what restic init does: a key, then the config.
func (f targetFixture) initialize(t *testing.T, g storageFixture, key string) {
	t.Helper()
	g.do(t, "POST", "?create=true", nil, 200)
	g.do(t, "POST", "keys/"+nameOf(key), strings.NewReader(key), 200)
	g.do(t, "POST", "config", strings.NewReader("config "+key), 200)
}

// secondServer enrolls another server with an initialized repository on the workspace's current target.
func (f targetFixture) secondServer(t *testing.T) storageFixture {
	t.Helper()
	g := f.storageFixture
	g.server, g.token = f.hub.Enroll(t, f.seed.W.Slug)
	f.initialize(t, g, "two")
	f.hub.Exec(t, "UPDATE servers SET name=CASE id WHEN ? THEN 'app' ELSE 'db' END WHERE id IN (?,?)", f.server, f.server, g.server)
	return g
}

// changeDue proposes and approves the bucket "next" and makes the change due.
func (f targetFixture) changeDue(t *testing.T) string {
	t.Helper()
	body := f.ownBucket(s3test.SecretKey)
	body["name"], body["bucket"] = "Next", "next"
	var next targetView
	f.propose(t, body, 201, "").Decode(&next)
	f.approveDue(t, next.ID)
	return next.ID
}

// refuse answers status to every request for one of the paths, a listing's prefix included.
func (f targetFixture) refuse(status int, paths ...string) {
	f.m.s3.SetFail(func(r *http.Request) int {
		where := r.URL.Path + "?" + r.URL.Query().Get("prefix")
		if slices.ContainsFunc(paths, func(path string) bool { return strings.Contains(where, path) }) {
			return status
		}
		return 0
	})
}

func (f targetFixture) applyFails(t *testing.T, id, class string) {
	t.Helper()
	if err := f.hub.RunJob("backups_targets"); err == nil {
		t.Fatal("the apply run did not fail")
	}
	rows := f.hub.Read(t, "SELECT state,apply_error FROM backup_targets WHERE id=?", id)
	if rows[0]["state"] != "approved" || rows[0]["apply_error"] != class {
		t.Fatalf("change after a failed apply = %v, want %s", rows, class)
	}
}

// hoursPass ages a due change and what its tries saw without moving the clock, which would start the job.
func (f targetFixture) hoursPass(t *testing.T, hours int64) {
	t.Helper()
	ms := hours * time.Hour.Milliseconds()
	f.hub.Exec(t, "UPDATE backup_targets SET effective_ms=effective_ms-? WHERE state='approved'", ms)
	f.hub.Exec(t, "UPDATE backup_repos SET unreadable_since_ms=unreadable_since_ms-? WHERE unreadable_since_ms IS NOT NULL", ms)
}

func (f targetFixture) state(t *testing.T, id string) any {
	t.Helper()
	return f.hub.Read(t, "SELECT state FROM backup_targets WHERE id=?", id)[0]["state"]
}

// The key of the current bucket is replaced in place: probed first, confirmed, without an approval or a wait, and
// frozen repositories in the same place are readable with it again (S14-TGT-11, S14-API-8).
func TestS14_TGT_11_S14_API_8_ReplacesTheAccessKeyInPlace(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	path, confirm := f.base+"/target/key", apptest.Confirm("backup.target_key", f.seed.W.ID)
	key := map[string]any{"access_key_id": s3test.AccessKey, "secret_access_key": s3test.SecretKey}
	expectStatus(t, f.seed.Dev.Do("POST", path, key, confirm), 409, "invalid_state")

	f.initialize(t, f.storageFixture, "one")
	var frozen string
	for i, body := range []map[string]any{f.ownBucket(s3test.SecretKey), {"kind": "hub"}, f.ownBucket(s3test.SecretKey)} {
		var change targetView
		f.propose(t, body, 201, "").Decode(&change)
		f.approveDue(t, change.ID)
		runHousekeeping(t, f.hub, "backups_targets")
		if i == 0 {
			frozen = fixtureRepo(t, f.storageFixture)
		}
	}
	// The provider revoked the key both targets hold.
	f.hub.Exec(t, "UPDATE backup_targets SET access_key_id='AKIDREVOKED' WHERE kind='bucket'")
	read := f.storageFixture
	readFrozen := []string{"Authorization", repoReadToken(t, f.storageFixture, frozen, nil)}
	f.do(t, "GET", "config", nil, 503)
	read.do(t, "GET", "config", nil, 503, readFrozen...)

	expectStatus(t, f.seed.Obs.Do("POST", path, key), 403, "forbidden")
	expectStatus(t, f.seed.Dev.Do("POST", path, key), 403, "confirm_required")
	for _, field := range []string{"endpoint", "region", "bucket", "prefix", "name", "path_style"} {
		body := map[string]any{"access_key_id": s3test.AccessKey, "secret_access_key": s3test.SecretKey, field: "other"}
		if response := f.seed.Dev.Do("POST", path, body, confirm); response.Status() != 400 {
			t.Fatalf("a key change with %s = %d %s", field, response.Status(), response.Body())
		}
	}
	missing := expectStatus(t, f.seed.Dev.Do("POST", path, map[string]any{"access_key_id": " "}, confirm), 400, "validation")
	if body := string(missing.Body()); !strings.Contains(body, `"access_key_id"`) || !strings.Contains(body, `"secret_access_key"`) {
		t.Fatalf("validation = %s", body)
	}
	wrong := map[string]any{"access_key_id": s3test.AccessKey, "secret_access_key": "wrong-secret"}
	before := f.hub.Read(t, "SELECT id,access_key_id,secret_key FROM backup_targets ORDER BY id")
	failed := string(expectStatus(t, f.seed.Dev.Do("POST", path, wrong, confirm), 422, "probe_failed").Body())
	if !strings.Contains(failed, `"put"`) || strings.Contains(failed, "wrong-secret") {
		t.Fatalf("probe failure = %s", failed)
	}
	for i, row := range f.hub.Read(t, "SELECT id,access_key_id,secret_key FROM backup_targets ORDER BY id") {
		if row["secret_key"] != before[i]["secret_key"] || row["access_key_id"] != before[i]["access_key_id"] {
			t.Fatal("a failed probe stored the key")
		}
	}

	var issued struct {
		Token string `json:"confirm_token"`
	}
	expectStatus(t, f.seed.Dev.Do("POST", "/api/watchet/auth/confirm", map[string]string{
		"password": apptest.Password, "action": "backup.target_key", "target": f.seed.W.ID,
	}), 200, "").Decode(&issued)
	once := apptest.Header("X-Watchet-Confirm", issued.Token)
	replaced := string(expectStatus(t, f.seed.Dev.Do("POST", path, key, once), 200, "").Body())
	expectStatus(t, f.seed.Dev.Do("POST", path, key, once), 403, "confirm_invalid")
	if strings.Contains(replaced, s3test.SecretKey) || !strings.Contains(replaced, `"state":"active"`) {
		t.Fatalf("answer = %s", replaced)
	}
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != "config one" {
		t.Fatalf("config with the new key = %q", raw)
	}
	if raw, _ := read.do(t, "GET", "config", nil, 200, readFrozen...); string(raw) != "config one" {
		t.Fatalf("config of the frozen repository = %q", raw)
	}
	if v := f.view(t, f.seed.Dev); v.Current == nil || v.Current.AccessKeyID != s3test.AccessKey || v.Pending != nil {
		t.Fatalf("targets = %+v", v)
	}
	if n := f.m.spy.count("backup_target_key_replaced"); n != 1 {
		t.Fatalf("key alerts = %d", n)
	}
	rows := f.hub.Read(t, "SELECT meta FROM audit_log WHERE action='backup_target.key'")
	if len(rows) != 1 || strings.Contains(rows[0]["meta"].(string), s3test.SecretKey) || strings.Contains(rows[0]["meta"].(string), s3test.AccessKey) {
		t.Fatalf("audit = %v", rows)
	}
	secret, _ := f.hub.EnableTOTP(f.seed.Dev)
	expectStatus(t, f.seed.Dev.Do("POST", "/api/watchet/auth/confirm", map[string]string{
		"password": apptest.Password, "action": "backup.target_key", "target": f.seed.W.ID,
	}), 403, "totp_code_required")
	expectStatus(t, f.seed.Dev.Do("POST", path, key, apptest.ConfirmTOTP("backup.target_key", f.seed.W.ID, secret)), 200, "")
}

// A change that cannot be applied says why to those who can act on it, alerts the workspace once, and does not hold
// back another workspace's change; cancelling it clears the error (S14-TGT-12).
func TestS14_TGT_12_FailedApplyIsShownAndAlertsOnce(t *testing.T) {
	f, _ := newOwnBucketFixture(t)
	next := f.changeDue(t)
	f.hub.Exec(t, `INSERT INTO backup_targets(id,workspace_id,kind,state,proposed_by,proposed_ms,approved_ms,effective_ms,updated)
SELECT 'other',?,'hub','approved','u',1,1,effective_ms+1,1 FROM backup_targets WHERE id=?`, f.seed.W2.ID, next)
	f.hub.Clock().Advance(2 * time.Millisecond)
	f.refuse(http.StatusForbidden, "/own")
	f.applyFails(t, next, "old_denied")
	if state := f.state(t, "other"); state != "active" {
		t.Fatalf("another workspace's change = %v", state)
	}
	f.refuse(http.StatusNotFound, "/own")
	f.applyFails(t, next, "old_missing")
	f.refuse(http.StatusServiceUnavailable, "/own")
	f.applyFails(t, next, "old_failed")
	f.refuse(http.StatusForbidden, "/next")
	f.applyFails(t, next, "new_denied")
	if n := f.m.spy.count("backup_target_failed"); n != 1 {
		t.Fatalf("failure alerts = %d", n)
	}
	if reason := f.m.spy.reason("backup_target_failed"); !strings.Contains(reason, `"Next"`) || strings.Contains(reason, f.m.s3.URL) {
		t.Fatalf("failure alert = %q", reason)
	}
	if v := f.view(t, f.seed.Dev); v.Pending == nil || v.Pending.ApplyError != "new_denied" || v.Pending.ApplyErrorMS == nil {
		t.Fatalf("a manager sees %+v", v.Pending)
	}
	if v := f.view(t, f.seed.Obs); v.Pending == nil || v.Pending.ApplyError != "" || v.Pending.ApplyErrorMS != nil {
		t.Fatalf("an observer sees %+v", v.Pending)
	}
	if list := string(expectStatus(t, f.seed.Adm.Do("GET", "/api/watchet/hub/backups/targets", nil), 200, "").Body()); !strings.Contains(list, `"apply_error":"new_denied"`) {
		t.Fatalf("admin list = %s", list)
	}
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/cancel", nil), 200, "")
	if rows := f.hub.Read(t, "SELECT apply_error,apply_error_ms FROM backup_targets WHERE id=?", next); rows[0]["apply_error"] != "" || rows[0]["apply_error_ms"] != nil {
		t.Fatalf("a cancelled change keeps its error: %v", rows)
	}

	f.m.s3.SetFail(nil)
	retried := f.changeDue(t)
	f.hub.Exec(t, "UPDATE backup_targets SET endpoint='http://127.0.0.1:1' WHERE state='active' AND kind='bucket'")
	f.applyFails(t, retried, "old_unreachable")
	if n := f.m.spy.count("backup_target_failed"); n != 2 {
		t.Fatalf("failure alerts after a second change = %d", n)
	}
}

// A server whose old repository could not be read for 24 hours starts an empty one on the new storage, which restic
// initializes with the password the server has; the servers whose repository is readable keep their keys
// (S14-TGT-13).
func TestS14_TGT_13_UnreadableOldRepositoryStartsEmpty(t *testing.T) {
	f, _ := newOwnBucketFixture(t)
	g := f.secondServer(t)
	old := fixtureRepo(t, f.storageFixture)
	next := f.changeDue(t)
	f.refuse(http.StatusForbidden, old)
	f.applyFails(t, next, "old_denied")
	f.hoursPass(t, 23)
	f.applyFails(t, next, "old_denied")

	// An error of the new storage is no sign that the old one is gone, and one readable try starts the wait again.
	f.refuse(http.StatusForbidden, old, "/next")
	f.hoursPass(t, 2)
	f.applyFails(t, next, "new_denied")
	f.refuse(http.StatusForbidden, "/next")
	f.applyFails(t, next, "new_denied")
	f.refuse(http.StatusServiceUnavailable, old)
	f.applyFails(t, next, "old_failed")
	f.refuse(http.StatusForbidden, old)
	f.applyFails(t, next, "old_denied")
	f.hoursPass(t, 25)
	runHousekeeping(t, f.hub, "backups_targets")
	if state := f.state(t, next); state != "active" {
		t.Fatalf("change after 24 hours = %v", state)
	}
	f.m.s3.SetFail(nil)

	fresh := fixtureRepo(t, f.storageFixture)
	if versions := f.m.s3.Versions("next", "client/dumps/"+fresh+"/"); len(versions) != 0 {
		t.Fatalf("the new repository is not empty: %+v", versions)
	}
	rows := f.hub.Read(t, "SELECT initialized_ms FROM backup_repos WHERE id=?", fresh)
	if rows[0]["initialized_ms"] != nil {
		t.Fatal("the empty repository counts as initialized")
	}
	if raw, _ := g.do(t, "GET", "config", nil, 200); string(raw) != "config two" {
		t.Fatalf("config of the readable server = %q", raw)
	}
	g.do(t, "GET", "keys/"+nameOf("two"), nil, 200)
	if reason := f.m.spy.reason("backup_target_applied"); !strings.HasSuffix(reason, "again on: app") || !strings.Contains(reason, "sudo watchet-agent backup setup") {
		t.Fatalf("applied notice = %q", reason)
	}
	if v := f.view(t, f.seed.Obs); !slices.Equal(v.SetupServers, []string{"app"}) || v.Current.ApplyError != "" {
		t.Fatalf("targets after the change = %+v", v)
	}
	if row := f.hub.Read(t, "SELECT archived_reason FROM backup_repos WHERE id=?", old); row[0]["archived_reason"] != "target_changed" {
		t.Fatalf("old repository = %v", row)
	}

	restic := fixtureRestic(t, f.storageFixture)
	restic(f.server, f.token, "init")
	file := filepath.Join(t.TempDir(), "dump.sql")
	if err := os.WriteFile(file, []byte("SELECT 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	restic(f.server, f.token, "backup", file)
	if v := f.view(t, f.seed.Obs); len(v.SetupServers) != 0 {
		t.Fatalf("servers to set up after setup ran = %v", v.SetupServers)
	}
}

// Objects missing from an initialized repository are lost data, not a repository without keys: the change waits
// (S14-TGT-13). A repository no one initialized moves as it is.
func TestS14_TGT_13_MissingDataIsNotAnEmptyRepository(t *testing.T) {
	f, _ := newOwnBucketFixture(t)
	g := f.storageFixture
	g.server, g.token = f.hub.Enroll(t, f.seed.W.Slug)
	g.do(t, "POST", "?create=true", nil, 200)
	client, err := s3.New(f.m.s3.Config("own"), f.m.http, f.m.now)
	if err != nil {
		t.Fatal(err)
	}
	prefix := "client/dumps/" + fixtureRepo(t, f.storageFixture) + "/"
	next := f.changeDue(t)
	if err := client.Delete(t.Context(), prefix+"keys/"+nameOf("one"), ""); err != nil {
		t.Fatal(err)
	}
	f.applyFails(t, next, "old_missing")
	putObject(t, client, prefix+"keys/"+nameOf("one"), "one")
	if err := client.Delete(t.Context(), prefix+"config", ""); err != nil {
		t.Fatal(err)
	}
	f.applyFails(t, next, "old_missing")
	putObject(t, client, prefix+"config", "config one")
	runHousekeeping(t, f.hub, "backups_targets")
	if state := f.state(t, next); state != "active" {
		t.Fatalf("change with the data back = %v", state)
	}
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != "config one" {
		t.Fatalf("config = %q", raw)
	}
	if v := f.view(t, f.seed.Dev); len(v.SetupServers) != 0 {
		t.Fatalf("servers to set up again = %v", v.SetupServers)
	}
}

// What an earlier try copied decides how a server whose old repository is gone goes on: a complete copy is used as
// it is, keys without a config are removed so that setup can initialize the repository (S14-TGT-13).
func TestS14_TGT_13_EarlierCopies(t *testing.T) {
	f, _ := newOwnBucketFixture(t)
	g := f.secondServer(t)
	olds := []string{fixtureRepo(t, f.storageFixture), fixtureRepo(t, g)}
	next := f.changeDue(t)
	f.m.s3.SetFail(func(r *http.Request) int {
		if strings.Contains(r.URL.Path, olds[1]) || strings.Contains(r.URL.Query().Get("prefix"), olds[1]) {
			return http.StatusForbidden
		}
		return 0
	})
	f.applyFails(t, next, "old_denied") // the first server is copied whole
	f.m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/next/") && strings.HasSuffix(r.URL.Path, "/config") {
			return http.StatusForbidden
		}
		return 0
	})
	f.applyFails(t, next, "new_denied") // the second one's keys only
	f.refuse(http.StatusForbidden, "/own")
	f.applyFails(t, next, "old_denied")
	f.hoursPass(t, 25)
	runHousekeeping(t, f.hub, "backups_targets")
	f.m.s3.SetFail(nil)
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != "config one" {
		t.Fatalf("config of the copied repository = %q", raw)
	}
	if versions := f.m.s3.Versions("next", "client/dumps/"+fixtureRepo(t, g)+"/"); len(versions) != 0 {
		t.Fatalf("the empty repository holds %+v", versions)
	}
	if v := f.view(t, f.seed.Dev); !slices.Equal(v.SetupServers, []string{"db"}) {
		t.Fatalf("servers to set up again = %v", v.SetupServers)
	}
}

// Replacing the key during the last try's copies makes the old repository readable: the change does not start an
// empty one (S14-TGT-11, S14-TGT-13).
func TestS14_TGT_11_S14_TGT_13_NewKeyStopsTheEmptyStart(t *testing.T) {
	f, _ := newOwnBucketFixture(t)
	g := f.secondServer(t)
	old := fixtureRepo(t, f.storageFixture)
	next := f.changeDue(t)
	f.refuse(http.StatusForbidden, old)
	f.applyFails(t, next, "old_denied")
	f.hoursPass(t, 25)
	key := map[string]any{"access_key_id": s3test.AccessKey, "secret_access_key": s3test.SecretKey}
	replaced := make(chan int, 1)
	f.m.s3.SetFail(func(r *http.Request) int {
		where := r.URL.Path + "?" + r.URL.Query().Get("prefix")
		if strings.Contains(where, old) {
			return http.StatusForbidden
		}
		if strings.HasPrefix(r.URL.Path, "/next") && len(replaced) == 0 {
			replaced <- f.seed.Dev.Do("POST", f.base+"/target/key", key, apptest.Confirm("backup.target_key", f.seed.W.ID)).Status()
		}
		return 0
	})
	runHousekeeping(t, f.hub, "backups_targets")
	f.m.s3.SetFail(nil)
	select {
	case status := <-replaced:
		if status != http.StatusOK {
			t.Fatalf("key change during the copy = %d", status)
		}
	default:
		t.Fatal("the last try asked the new storage for nothing")
	}
	if state := f.state(t, next); state != "approved" {
		t.Fatalf("change with a new key = %v", state)
	}
	runHousekeeping(t, f.hub, "backups_targets")
	for server, config := range map[*storageFixture]string{&f.storageFixture: "config one", &g: "config two"} {
		if raw, _ := server.do(t, "GET", "config", nil, 200); string(raw) != config {
			t.Fatalf("config = %q, want %q", raw, config)
		}
	}
}
