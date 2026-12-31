package backups_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func seedReadToken(t *testing.T, f storageFixture, issuer bool, asOf *int64) string {
	t.Helper()
	token, hash := auth.NewToken("wtr_")
	id := db.NewID(f.hub.Clock())
	var user any
	if issuer {
		user = f.hub.Read(t, "SELECT id FROM users WHERE email='dev@test.local'")[0]["id"]
	}
	now := f.hub.Clock().Now()
	f.hub.Exec(t, `INSERT INTO backup_read_tokens(id,repo_id,user_id,token_hash,created_ms,expires_ms,as_of_ms)
SELECT ?,id,?,?,?,?,? FROM backup_repos WHERE server_id=?`, id, user, hash[:], now.UnixMilli(), now.Add(time.Hour).UnixMilli(), asOf, f.server)
	return "read-" + id + " " + token
}

func readTokenHeader(raw string) string {
	user, password, _ := strings.Cut(raw, " ")
	req := http.Request{Header: make(http.Header)}
	req.SetBasicAuth(user, password)
	return req.Header.Get("Authorization")
}

func TestS5_TOK_2_S5_TOK_3_ReadAccessFollowsIssuer(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	key := nameOf("key")
	f.do(t, "POST", "keys/"+key, strings.NewReader("key"), 200)
	token := seedReadToken(t, f, true, nil)
	header := readTokenHeader(token)
	read := func(path string, want int) {
		t.Helper()
		f.do(t, "GET", path, nil, want, "Authorization", header)
	}
	read("keys/"+key, 200)
	f.do(t, "HEAD", "keys/"+key, nil, 200, "Authorization", header)
	f.do(t, "POST", "keys/"+key, strings.NewReader("key"), 403, "Authorization", header)
	f.do(t, "DELETE", "keys/"+key, nil, 403, "Authorization", header)
	f.do(t, "POST", "?create=true", nil, 403, "Authorization", header)
	other, otherToken := f.hub.Enroll(t, "matrix-w2")
	g := f
	g.server, g.token = other, otherToken
	g.do(t, "GET", "keys/", nil, 403, "Authorization", header)
	used := func() any { return f.hub.Read(t, "SELECT last_used_ms FROM backup_read_tokens")[0]["last_used_ms"] }
	first := used()
	if first == nil {
		t.Fatal("token did not record last use")
	}
	f.hub.Clock().Advance(30 * time.Second)
	read("keys/"+key, 200)
	if used() != first {
		t.Fatal("token touched more than once in a minute")
	}
	f.hub.Clock().Advance(30 * time.Second)
	read("keys/"+key, 200)
	if used() == first {
		t.Fatal("token use timestamp was not refreshed")
	}
	f.hub.Exec(t, "UPDATE users SET disabled=1 WHERE email='dev@test.local'")
	read("keys/"+key, 401)
	f.hub.Exec(t, "UPDATE users SET disabled=0 WHERE email='dev@test.local'")
	f.hub.Exec(t, "UPDATE workspace_members SET role='observer', permissions='[]' WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')")
	read("keys/"+key, 401)
	f.hub.Exec(t, "UPDATE workspace_members SET role='developer', permissions=? WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')", allPermissions)
	f.hub.Exec(t, "UPDATE workspaces SET status='suspended' WHERE slug='matrix-w'")
	read("keys/"+key, 401)
	f.hub.Exec(t, "UPDATE workspaces SET status='active' WHERE slug='matrix-w'")
	f.hub.Exec(t, "DELETE FROM workspace_members WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')")
	read("keys/"+key, 401)
	header = readTokenHeader(seedReadToken(t, f, false, nil))
	read("keys/"+key, 200)
	f.hub.Clock().Advance(time.Hour)
	read("keys/"+key, 401)
}

func TestS5_TOK_2_TokenInUseLivesUpToADay(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	idle, used := readTokenHeader(seedReadToken(t, f, true, nil)), readTokenHeader(seedReadToken(t, f, true, nil))
	read := func(header string, want int) {
		t.Helper()
		f.do(t, "GET", "keys/", nil, want, "Authorization", header)
	}
	const step = 45 * time.Minute
	for spent := step; spent < 24*time.Hour; spent += step {
		f.hub.Clock().Advance(step)
		read(used, 200)
	}
	read(idle, 401)
	f.hub.Clock().Advance(step)
	read(used, 401)

	revoked := readTokenHeader(seedReadToken(t, f, true, nil))
	read(revoked, 200)
	f.hub.Clock().Advance(step)
	read(revoked, 200)
	f.hub.Exec(t, "UPDATE users SET disabled=1 WHERE email='dev@test.local'")
	read(revoked, 401)
}

func TestS5_TOK_5_PointInTimeView(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	types := []string{"keys", "locks", "index", "snapshots", "data"}
	for _, kind := range types {
		f.do(t, "POST", kind+"/"+nameOf("before-"+kind), strings.NewReader("before-"+kind), 200)
	}
	at := f.hub.Clock().Now().UnixMilli()
	f.hub.Clock().Advance(24 * time.Hour)
	for _, kind := range types {
		f.do(t, "POST", kind+"/"+nameOf("after-"+kind), strings.NewReader("after-"+kind), 200)
	}
	for _, kind := range []string{"index", "snapshots", "data"} {
		moveFixtureToTrash(t, f, kind, nameOf("before-"+kind))
	}
	token := readTokenHeader(seedReadToken(t, f, true, &at))
	for _, kind := range types {
		raw, _ := f.do(t, "GET", kind+"/", nil, 200, "Authorization", token)
		var names []string
		if json.Unmarshal(raw, &names) != nil {
			t.Fatalf("%s list = %s", kind, raw)
		}
		if kind == "locks" {
			if len(names) != 0 {
				t.Fatalf("point-in-time lock listing = %s", raw)
			}
			f.do(t, "GET", kind+"/"+nameOf("before-"+kind), nil, 404, "Authorization", token)
		} else {
			if len(names) != 1 || names[0] != nameOf("before-"+kind) {
				t.Fatalf("%s list = %s", kind, raw)
			}
			body, _ := f.do(t, "GET", kind+"/"+names[0], nil, 200, "Authorization", token)
			if string(body) != "before-"+kind {
				t.Fatalf("%s content = %q", kind, body)
			}
			f.do(t, "HEAD", kind+"/"+names[0], nil, 200, "Authorization", token)
		}
		f.do(t, "GET", kind+"/"+nameOf("after-"+kind), nil, 404, "Authorization", token)
	}
	f.do(t, "GET", "config", nil, 200, "Authorization", token)
}

func moveFixtureToTrash(t *testing.T, f storageFixture, kind, name string) {
	t.Helper()
	relative := filepath.Join(kind, name)
	if kind == "data" {
		relative = filepath.Join(kind, name[:2], name)
	}
	day := f.hub.Clock().Now().UTC().Format("2006-01-02")
	dir := filepath.Join(f.root, "restic-trash", f.server, day, kind)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(f.root, "restic", f.server, relative), filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

type lifecycleModule struct {
	policyModule
}

func (m *lifecycleModule) Register(a *app.App, r *httpx.Router) error {
	if err := m.policyModule.Register(a, r); err != nil {
		return err
	}
	return m.storage.RegisterRepositoryLifecycle(a.Servers, a.Maintenance)
}

func TestS5_REPO_2_S5_REPO_3_S5_REPO_4_ArchiveAndWorkspacePurge(t *testing.T) {
	m := &lifecycleModule{}
	m.dir = t.TempDir()
	m.free = &atomic.Int64{}
	m.free.Store(50 << 30)
	m.spy = &backupAlertSpy{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(m))
	f := enrollStorageFixture(t, h, m.dir)
	f.do(t, "POST", "?create=true", nil, 200)
	name := nameOf("file")
	f.do(t, "POST", "snapshots/"+name, strings.NewReader("file"), 200)
	repo := h.Read(t, "SELECT id,workspace_id FROM backup_repos WHERE server_id=?", f.server)[0]
	id, ws := repo["id"].(string), repo["workspace_id"].(string)
	h.Exec(t, "INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('src',?,'db','sqlite',1,1)", f.server)
	h.Exec(t, "INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('job','src',1,1,1)")
	h.Exec(t, `INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,job_id,file_name,time_ms,received_ms,size_bytes)
VALUES (?,?,?,'db','job','db.sql',1,1,4)`, id, name, name[:8])
	header := readTokenHeader(seedReadToken(t, f, true, nil))
	if err := m.app.DB.Write(t.Context(), func(tx *db.Tx) error {
		return m.app.Servers.Delete(tx.Context(), tx, ws, f.server, "cli")
	}); err != nil {
		t.Fatal(err)
	}
	if rows := h.Read(t, "SELECT archived_reason FROM backup_repos WHERE id=?", id); len(rows) != 1 || rows[0]["archived_reason"] != "server_deleted" {
		t.Fatalf("archive = %v", rows)
	}
	if rows := h.Read(t, "SELECT job_id FROM backup_snapshots WHERE repo_id=?", id); len(rows) != 1 || rows[0]["job_id"] != nil {
		t.Fatalf("archived snapshots = %v", rows)
	}
	f.do(t, "GET", "snapshots/"+name, nil, 200, "Authorization", header)
	for range 2 {
		if err := m.storage.PurgeWorkspace(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
	}
	if rows := h.Read(t, "SELECT workspace_purged_ms FROM backup_repos WHERE id=?", id); len(rows) != 1 || rows[0]["workspace_purged_ms"] == nil {
		t.Fatalf("purged workspace repository = %v", rows)
	}
	f.do(t, "GET", "snapshots/"+name, nil, 401, "Authorization", header)
	header = readTokenHeader(seedReadToken(t, f, false, nil))
	f.do(t, "GET", "snapshots/"+name, nil, 200, "Authorization", header)
}
