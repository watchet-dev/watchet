package backups_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
	"github.com/watchet-dev/watchet/internal/hub/sftp/sftptest"
	"github.com/watchet-dev/watchet/internal/proto"
)

const (
	serverPassword = "fixture-password"
	serverPath     = "backups/client"
	lowSpace       = "backup_target_low"
)

// serverFixture is a workspace whose dumps are on the hub's disk, an SFTP server and an S3 bucket "own" to move to.
type serverFixture struct {
	targetFixture
	server *sftptest.Server
	// blocked refuses every connection, as the workspace's network rules do.
	blocked *atomic.Bool
}

func newServerFixture(t *testing.T) serverFixture {
	t.Helper()
	return startServerFixture(t, sftptest.New(t, sftptest.Behavior{Password: serverPassword}), 14)
}

func startServerFixture(t *testing.T, server *sftptest.Server, minKeepDays int) serverFixture {
	t.Helper()
	m, blocked := &bucketModule{}, &atomic.Bool{}
	m.s3 = s3test.New(m.now)
	t.Cleanup(m.s3.Close)
	m.s3.AddBucket("own", "", nil)
	m.config, m.http = m.s3.Config, m.s3.Client()
	var workspace atomic.Value
	m.dial = func(ctx context.Context, ws, _, _ string) (net.Conn, error) {
		if blocked.Load() || ws != workspace.Load() {
			return nil, egress.ErrNotAllowed
		}
		// The deadline of a request is on the hub's test clock, the dialer goes by the real one.
		return (&net.Dialer{}).DialContext(context.WithoutCancel(ctx), "tcp", server.Address())
	}
	f := startBucketFixture(t, m, minKeepDays)
	workspace.Store(f.seed.W.ID)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	return serverFixture{targetFixture{f, m, "/api/watchet/w/" + f.seed.W.Slug + "/backups"}, server, blocked}
}

// onServer is a proposal of the SFTP server with some fields changed.
func (f serverFixture) onServer(change map[string]any) map[string]any {
	body := map[string]any{
		"kind": "sftp", "name": "NAS", "host": f.server.Host, "port": f.server.Port, "username": sftptest.User,
		"path": serverPath + "/", "auth": "password", "password": serverPassword, "host_key": f.server.HostKey(),
	}
	maps.Copy(body, change)
	return body
}

// move changes the workspace's storage and applies the change at once.
func (f serverFixture) move(t *testing.T, body map[string]any) string {
	t.Helper()
	var change targetView
	f.propose(t, body, 201, "").Decode(&change)
	f.approveDue(t, change.ID)
	runHousekeeping(t, f.hub, "backups_targets")
	if state := f.state(t, change.ID); state != "active" {
		t.Fatalf("state after the apply = %v", state)
	}
	return change.ID
}

// file is the place of a file on the server, under the storage's path.
func (f serverFixture) file(parts ...string) string {
	return filepath.Join(append([]string{f.server.Dir, serverPath}, parts...)...)
}

func (f serverFixture) today() string { return f.hub.Clock().Now().UTC().Format("2006-01-02") }

func (f serverFixture) login(t *testing.T, body any, status int, code string) *apptest.Response {
	t.Helper()
	return expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/login", body, apptest.Confirm("backup.target_key", f.seed.W.ID)), status, code)
}

type serverView struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"`
	Name            string `json:"name"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	Path            string `json:"path"`
	Auth            string `json:"auth"`
	HostKey         string `json:"host_key"`
	HostFingerprint string `json:"host_fingerprint"`
	PublicKey       string `json:"public_key"`
	FreeBytes       *int64 `json:"free_bytes"`
	TotalBytes      *int64 `json:"total_bytes"`
	SpaceMS         *int64 `json:"space_ms"`
	Error           string `json:"error"`
	ErrorMS         *int64 `json:"error_ms"`
	ApplyError      string `json:"apply_error"`
}

func (f serverFixture) targets(t *testing.T, c *apptest.Client) (current, pending *serverView) {
	t.Helper()
	var v struct{ Current, Pending *serverView }
	expectStatus(t, c.Do("GET", f.base+"/target", nil), 200, "").Decode(&v)
	return v.Current, v.Pending
}

func (f serverFixture) sshKey(t *testing.T) string {
	t.Helper()
	var key struct {
		PublicKey string `json:"public_key"`
	}
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/ssh-key", nil), 200, "").Decode(&key)
	return key.PublicKey
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

func writeServerFile(t *testing.T, path, content string, modified time.Time) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(content), 0o600),
		os.Chtimes(path, modified, modified)); err != nil {
		t.Fatal(err)
	}
}

func TestS19_STO_1_S19_STO_2_S19_STO_3_S19_STO_4_S19_STO_7_RepositoryOnAServer(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	repo := fixtureRepo(t, f.storageFixture)
	for path, mode := range map[string]fs.FileMode{
		"": 0o700 | fs.ModeDir, "data": 0o700 | fs.ModeDir, "config": 0o600, "keys/" + nameOf("one"): 0o600,
	} {
		if info, err := os.Stat(f.file(repo, path)); err != nil || info.Mode() != mode {
			t.Fatalf("%q = %v, %v", path, info, err)
		}
	}
	if raw, headers := f.do(t, "GET", "config", nil, 200); string(raw) != "config one" || headers.Get("Content-Length") != "10" {
		t.Fatalf("config = %q, %v", raw, headers)
	}
	f.do(t, "POST", "config", strings.NewReader("alternate"), 403)

	pack := nameOf("sample")
	for range 2 {
		f.do(t, "POST", "data/"+pack, strings.NewReader("sample"), 200)
	}
	info, err := os.Stat(f.file(repo, dataPath(pack)))
	if err != nil || info.Mode() != 0o600 || info.Size() != 6 || info.ModTime().Unix() != f.hub.Clock().Now().Unix() {
		t.Fatalf("the stored pack = %v, %v", info, err)
	}
	f.do(t, "POST", "data/"+nameOf("other"), strings.NewReader("bad hash"), 400)
	for _, folder := range []string{f.file(repo, ".tmp"), filepath.Join(f.root, "restic-spool")} {
		if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
			t.Fatalf("%s holds %v, %v", folder, entries, err)
		}
	}
	if raw, _ := f.do(t, "GET", "data/"+pack, nil, 206, "Range", "bytes=1-2"); string(raw) != "am" {
		t.Fatalf("range = %q", raw)
	}
	now := f.hub.Clock().Now()
	for _, stray := range []string{"data/zz/" + pack, "data/" + pack, "data/" + pack[:2] + "/short", "data/@eaDir/" + pack} {
		writeServerFile(t, f.file(repo, stray), "x", now)
	}
	if err := os.Symlink("/etc/hostname", f.file(repo, dataPath(pack[:2]+nameOf("link")[2:]))); err != nil {
		t.Fatal(err)
	}
	if names := listNames(t, f.storageFixture, "data"); !slices.Equal(names, []string{pack}) {
		t.Fatalf("packs = %v", names)
	}

	lock, snapshot, young := nameOf("lock"), nameOf("snapshot"), nameOf("young")
	f.do(t, "POST", "locks/"+lock, strings.NewReader("lock"), 200)
	for range 2 {
		f.do(t, "DELETE", "locks/"+lock, nil, 200)
	}
	f.do(t, "POST", "snapshots/"+snapshot, strings.NewReader("snapshot"), 200)
	f.do(t, "DELETE", "snapshots/"+snapshot, nil, 403)
	f.hub.Clock().Advance(15 * 24 * time.Hour)
	f.do(t, "POST", "snapshots/"+young, strings.NewReader("young"), 200)
	openWindow(t, f.storageFixture, f.m)
	f.do(t, "DELETE", "snapshots/"+young, nil, 403)
	for range 2 {
		f.do(t, "DELETE", "snapshots/"+snapshot, nil, 200)
	}
	trash := f.file("watchet-trash", repo, f.today(), "snapshots", snapshot)
	if raw, err := os.ReadFile(trash); err != nil || string(raw) != "snapshot" || exists(f.file(repo, "snapshots", snapshot)) {
		t.Fatalf("trash = %q, %v", raw, err)
	}
	if exists(f.file("watchet-trash", repo, f.today(), "locks")) {
		t.Fatal("a lock went to the trash")
	}

	// The files on the workspace's own server count for nobody but the server.
	f.hub.Exec(t, "UPDATE workspaces SET limit_backup_gb=0 WHERE id=?", f.seed.W.ID)
	runHousekeeping(t, f.hub, "backups_reconcile")
	counters := f.hub.Read(t, "SELECT used_bytes,trash_bytes,unknown_snapshots FROM backup_repos WHERE id=?", repo)[0]
	if counters["used_bytes"] != int64(len("config one")+len("one")+len("sample")+len("young")) || counters["trash_bytes"] != int64(8) ||
		counters["unknown_snapshots"] != int64(1) {
		t.Fatalf("counters = %v", counters)
	}
	f.do(t, "POST", "index/"+nameOf("index"), strings.NewReader("index"), 200)
}

func TestS19_STO_2_S19_STO_5_S19_STO_6_S19_STO_9_TrashOnAServer(t *testing.T) {
	t.Parallel()
	f := newServerFixture(t)
	h := f.hub
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	repo := fixtureRepo(t, f.storageFixture)
	before, after := nameOf("before"), nameOf("after")
	f.do(t, "POST", "snapshots/"+before, strings.NewReader("before"), 200)
	f.do(t, "POST", "locks/"+nameOf("lock"), strings.NewReader("lock"), 200)
	at := h.Clock().Now().UnixMilli()
	h.Clock().Advance(15 * 24 * time.Hour)
	f.do(t, "POST", "snapshots/"+after, strings.NewReader("after"), 200)
	openWindow(t, f.storageFixture, f.m)
	f.do(t, "DELETE", "snapshots/"+before, nil, 200)

	token := repoReadToken(t, f.storageFixture, repo, &at)
	if names := listNames(t, f.storageFixture, "snapshots", "Authorization", token); !slices.Equal(names, []string{before}) {
		t.Fatalf("point-in-time snapshots = %v", names)
	}
	if raw, _ := f.do(t, "GET", "snapshots/"+before, nil, 200, "Authorization", token); string(raw) != "before" {
		t.Fatalf("point-in-time content = %q", raw)
	}
	f.do(t, "GET", "snapshots/"+after, nil, 404, "Authorization", token)
	if names := listNames(t, f.storageFixture, "locks", "Authorization", token); len(names) != 0 {
		t.Fatalf("point-in-time locks = %v", names)
	}
	if names := listNames(t, f.storageFixture, "snapshots"); !slices.Equal(names, []string{after}) {
		t.Fatalf("current snapshots = %v", names)
	}

	// Maintenance moves a file to the trash while a list as of an earlier time runs: the file is in the list once.
	live, trashed := f.file(repo, "snapshots"), f.file("watchet-trash", repo, f.today(), "snapshots", before)
	if err := os.Rename(trashed, filepath.Join(live, before)); err != nil {
		t.Fatal(err)
	}
	f.server.Set(func(b *sftptest.Behavior) {
		b.Listing = func(dir string) {
			if dir == live {
				_ = os.Rename(filepath.Join(live, before), trashed)
			}
		}
	})
	if names := listNames(t, f.storageFixture, "snapshots", "Authorization", token); !slices.Equal(names, []string{before}) {
		t.Fatalf("a list during the maintenance = %v", names)
	}
	f.server.Set(func(b *sftptest.Behavior) { b.Listing = nil })

	day := f.today()
	days, err := f.m.storage.ListTrash(t.Context(), repo)
	if err != nil || !slices.Equal(days, []backups.TrashDay{{Day: day, Files: 1, Bytes: 6}}) {
		t.Fatalf("trash days = %+v, %v", days, err)
	}
	for _, moved := range []int{1, 0} {
		if restored, err := f.m.storage.RestoreTrash(t.Context(), f.storageFixture.server, day); err != nil || int(restored.Moved) != moved {
			t.Fatalf("restore = %+v, %v, want %d moved", restored, err, moved)
		}
	}
	if raw, _ := f.do(t, "GET", "snapshots/"+before, nil, 200, "Authorization", token); string(raw) != "before" {
		t.Fatalf("the restored snapshot in the point-in-time view = %q", raw)
	}
	f.do(t, "DELETE", "snapshots/"+before, nil, 200)
	var listed string
	repos, err := f.m.storage.ListDumpRepositories(t.Context())
	for _, r := range repos {
		if r.ID == repo {
			listed = r.Place()
		}
	}
	if err != nil || listed != "sftp" {
		t.Fatalf("the repository's place = %q, %v", listed, err)
	}

	// A NAS leaves files of its own in every folder; an upload cut off long ago is removed, a running one is not.
	writeServerFile(t, f.file("watchet-trash", repo, day, "snapshots", "Thumbs.db"), "x", h.Clock().Now())
	h.Clock().Advance(9 * 24 * time.Hour)
	writeServerFile(t, f.file(repo, ".tmp", "OLD"), "x", h.Clock().Now().Add(-25*time.Hour))
	writeServerFile(t, f.file(repo, ".tmp", "RUNNING"), "x", h.Clock().Now().Add(-time.Hour))
	prune := func() {
		t.Helper()
		h.AwaitHourlyMetrics(t)
		runHousekeeping(t, h, "maintenance_hourly")
	}
	f.blocked.Store(true)
	f.server.Drop()
	prune()
	if !exists(f.file("watchet-trash", repo, day, "snapshots", before)) {
		t.Fatal("the trash went without a connection")
	}
	f.blocked.Store(false)
	for range 2 {
		prune()
	}
	if exists(f.file("watchet-trash", repo, day, "snapshots", before)) || !exists(f.file("watchet-trash", repo, day, "snapshots", "Thumbs.db")) {
		t.Fatal("the expired trash was not removed, or more than it was")
	}
	if exists(f.file(repo, ".tmp", "OLD")) || !exists(f.file(repo, ".tmp", "RUNNING")) {
		t.Fatal("interrupted uploads were not told from running ones")
	}
	if rows := h.Read(t, "SELECT trash_bytes FROM backup_repos WHERE id=?", repo); rows[0]["trash_bytes"] != int64(0) {
		t.Fatalf("counters after the cleanup = %v", rows)
	}

	h.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason='server_deleted' WHERE id=?", repo)
	if err := f.m.storage.PurgeRepository(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	if !exists(f.file(repo, "config")) || len(h.Read(t, "SELECT id FROM backup_repos WHERE id=?", repo)) != 0 {
		t.Fatal("a purge must delete the hub's records and leave the client's files")
	}
}

func TestS19_STO_8_FailuresSayWhy(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	repo := fixtureRepo(t, f.storageFixture)
	pack := strings.Repeat("p", 4096)

	f.server.Set(func(b *sftptest.Behavior) { b.Full, b.FreeBytes = true, 100 })
	if raw, _ := f.do(t, "POST", "data/"+nameOf(pack), strings.NewReader(pack), 507); !strings.Contains(string(raw), `"target_full"`) {
		t.Fatalf("a full server = %s", raw)
	}
	if entries, err := os.ReadDir(f.file(repo, ".tmp")); err != nil || len(entries) != 0 || exists(f.file(repo, dataPath(nameOf(pack)))) {
		t.Fatalf("a failed upload left %v, %v", entries, err)
	}
	f.do(t, "GET", "config", nil, 200)
	if current, _ := f.targets(t, f.seed.Dev); current.Error != "full" {
		t.Fatalf("a read hides the full disk: %+v", current)
	}
	f.server.Set(func(b *sftptest.Behavior) { b.Full, b.ReadOnly = false, true })
	raw, headers := f.do(t, "POST", "data/"+nameOf(pack), strings.NewReader(pack), 503)
	if headers.Get("Retry-After") != "5" || !strings.Contains(string(raw), "storage_unavailable") {
		t.Fatalf("a refused write = %s, %v", raw, headers)
	}
	f.server.Set(func(b *sftptest.Behavior) { b.ReadOnly, b.FreeBytes = false, 50<<30 })
	f.do(t, "POST", "data/"+nameOf(pack), strings.NewReader(pack), 200)
	if current, _ := f.targets(t, f.seed.Dev); current.Error != "" {
		t.Fatalf("the error stays after a write that worked: %+v", current)
	}
}

func TestS19_STO_3_ServerWithoutFileTypes(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.server.Set(func(b *sftptest.Behavior) { b.NoTypes = true })
	f.move(t, f.onServer(nil))
	repo := fixtureRepo(t, f.storageFixture)
	pack, snapshot := nameOf("pack"), nameOf("snapshot")
	f.do(t, "POST", "data/"+pack, strings.NewReader("pack"), 200)
	f.do(t, "POST", "snapshots/"+snapshot, strings.NewReader("snapshot"), 200)
	if names := listNames(t, f.storageFixture, "data"); !slices.Equal(names, []string{pack}) {
		t.Fatalf("data = %v", names)
	}
	f.hub.Clock().Advance(15 * 24 * time.Hour)
	openWindow(t, f.storageFixture, f.m)
	f.do(t, "DELETE", "snapshots/"+snapshot, nil, 200)
	if days, err := f.m.storage.ListTrash(t.Context(), repo); err != nil || !slices.Equal(days, []backups.TrashDay{{Day: f.today(), Files: 1, Bytes: 8}}) {
		t.Fatalf("trash days = %+v, %v", days, err)
	}
}

func TestS19_STO_8_FailedRunNamesTheServer(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	agent := connectPolicyAgent(t, f.storageFixture, &f.m.policyModule)
	reportSources(t, f.storageFixture, agent, "app")
	workspace := schedulerWorkspace(t, f.storageFixture)
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	unavailable := func(class string) {
		t.Helper()
		f.server.Drop()
		// A request of the dropped session may still end as "unreachable".
		waitPolicy(t, func() bool {
			status := f.status(t, "GET", "config")
			current, _ := f.targets(t, f.seed.Dev)
			return status == 503 && current.Error == class
		})
	}
	for _, step := range []struct {
		name, want string
		breaks     func()
	}{
		{"full", "no space is left on the SFTP server", func() {
			lock, pack := nameOf("lock"), strings.Repeat("p", 4096)
			f.do(t, "POST", "locks/"+lock, strings.NewReader("lock"), 200)
			f.server.Set(func(b *sftptest.Behavior) { b.Full, b.FreeBytes = true, 0 })
			f.do(t, "POST", "data/"+nameOf(pack), strings.NewReader(pack), 507)
			f.do(t, "DELETE", "locks/"+lock, nil, 200)
			f.do(t, "GET", "config", nil, 200)
		}},
		{"blocked", "the network rules of the workspace do not allow the address of the SFTP server", func() {
			f.blocked.Store(true)
			unavailable("blocked")
		}},
		{"host key", "the SFTP server shows another host key: accept it in the storage settings", func() {
			f.blocked.Store(false)
			f.server.NewHostKey(t)
			unavailable("host_key")
		}},
	} {
		run, _, err := f.m.service.RunNow(t.Context(), workspace, job, nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if command, err := agent.Receive(ctx); err != nil || command.ID != run.CommandID {
			t.Fatalf("wire command: %+v %v", command, err)
		}
		step.breaks()
		id := db.NewID(f.hub.Clock())
		if err := agent.Send(ctx, proto.Envelope{
			V: 1, ID: id, Re: &run.CommandID, Type: "command_result", TS: f.hub.Clock().Now().Unix(),
			Data: []byte(`{"name":"backup.run","ok":true,"result":{"ok":false,"error":"restic failed","duration_ms":9}}`),
		}); err != nil {
			t.Fatal(err)
		}
		if ack, err := agent.Receive(ctx); err != nil || ack.Type != "ack" {
			t.Fatalf("result acknowledgement: %+v %v", ack, err)
		}
		if got, err := backups.ReadRun(ctx, f.m.app.DB.Reader(), workspace, run.ID); err != nil || got.Error != step.want {
			t.Fatalf("%s: the run says %q, %v", step.name, got.Error, err)
		}
	}
}

// status sends a request to the repository and returns only its status.
func (f storageFixture) status(t *testing.T, method, path string) int {
	t.Helper()
	req, err := f.request(t.Context(), method, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestS19_CON_2_RequestsShareOneConnection(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	f.do(t, "GET", "config", nil, 200)
	opened := f.server.Connections.Load()
	for i := range 5 {
		body := fmt.Sprint(i)
		f.do(t, "POST", "index/"+nameOf(body), strings.NewReader(body), 200)
		f.do(t, "GET", "index/"+nameOf(body), nil, 200)
	}
	if n := f.server.Connections.Load(); n != opened {
		t.Fatalf("ten requests opened %d connections", n-opened)
	}
	f.server.Drop()
	waitPolicy(t, func() bool { return f.status(t, "GET", "config") == 200 })
	if n := f.server.Connections.Load(); n != opened+1 {
		t.Fatalf("a lost connection was replaced by %d", n-opened)
	}
}

func TestS19_TGT_1_S19_TGT_2_S19_TGT_3_S19_TGT_4_S19_API_1_S19_API_2_S19_API_3_ProposeAServer(t *testing.T) {
	f := newServerFixture(t)
	address := map[string]any{"host": f.server.Host, "port": f.server.Port}
	for _, path := range []string{"/target/host-key", "/target/ssh-key", "/target/login"} {
		expectStatus(t, f.seed.Obs.Do("POST", f.base+path, address), 403, "forbidden")
	}
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/host-key", map[string]any{"host": "nas example", "port": 70000}), 400, "validation")
	var seen backups.ServerKey
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/host-key", address), 200, "").Decode(&seen)
	if seen.HostKey != f.server.HostKey() || seen.Type != "ssh-ed25519" || !strings.HasPrefix(seen.Fingerprint, "SHA256:") || f.server.SignIns.Load() != 0 {
		t.Fatalf("host key = %+v after %d sign-ins", seen, f.server.SignIns.Load())
	}
	for field, value := range map[string]any{
		"name": " ", "host": "", "port": 70000, "username": "back up", "path": "a/../../b", "auth": "agent", "password": "a\nb", "host_key": "ssh-ed25519 x",
	} {
		if failed := string(f.propose(t, f.onServer(map[string]any{field: value}), 400, "validation").Body()); !strings.Contains(failed, `"`+field+`"`) {
			t.Fatalf("%s: %s", field, failed)
		}
	}
	for _, mixed := range []map[string]any{
		f.onServer(map[string]any{"bucket": "own"}),
		{"kind": "hub", "host": "nas.example.com"},
		{"kind": "bucket", "name": "B", "endpoint": "https://s3.example.com", "bucket": "own", "access_key_id": "K", "secret_access_key": "S", "host": "nas.example.com"},
	} {
		if failed := string(f.propose(t, mixed, 400, "validation").Body()); !strings.Contains(failed, `"kind"`) {
			t.Fatalf("settings of two kinds: %s", failed)
		}
	}

	withKey := f.onServer(map[string]any{"auth": "key"})
	delete(withKey, "password")
	f.propose(t, withKey, 400, "validation")
	public := f.sshKey(t)
	if again := f.sshKey(t); again != public || !strings.HasPrefix(public, "ssh-ed25519 ") {
		t.Fatalf("public keys = %q, %q", public, again)
	}
	if failed := string(f.propose(t, withKey, 422, "probe_failed").Body()); !strings.Contains(failed, `"login"`) || !strings.Contains(failed, `"denied"`) {
		t.Fatalf("a key that is not installed: %s", failed)
	}
	f.server.Set(func(b *sftptest.Behavior) { b.PublicKey = public })
	signIns := f.server.SignIns.Load()
	f.server.NewHostKey(t)
	if failed := string(f.propose(t, withKey, 422, "probe_failed").Body()); !strings.Contains(failed, `"host_key"`) || f.server.SignIns.Load() != signIns {
		t.Fatalf("another host key after %d sign-ins: %s", f.server.SignIns.Load()-signIns, failed)
	}
	withKey["host_key"] = f.server.HostKey()
	response := f.propose(t, withKey, 201, "")
	var proposed serverView
	response.Decode(&proposed)
	if proposed.Kind != "sftp" || proposed.Host != f.server.Host || proposed.Port != f.server.Port || proposed.Username != sftptest.User ||
		proposed.Path != serverPath || proposed.Auth != "key" || proposed.HostKey != f.server.HostKey() || proposed.PublicKey != public ||
		proposed.HostFingerprint == "" || proposed.HostFingerprint == seen.Fingerprint ||
		proposed.FreeBytes == nil || *proposed.FreeBytes != 50<<30 || *proposed.TotalBytes != 100<<30 || proposed.SpaceMS == nil {
		t.Fatalf("proposed = %s", response.Body())
	}
	if entries, err := os.ReadDir(f.file()); err != nil || len(entries) != 0 {
		t.Fatalf("the probe left %v, %v", entries, err)
	}
	stored := f.hub.Read(t, "SELECT private_key,(SELECT secret_key FROM backup_targets) secret FROM backup_ssh_keys")
	for _, sealed := range []any{stored[0]["private_key"], stored[0]["secret"]} {
		if text, ok := sealed.(string); !ok || text == "" || strings.Contains(text, "PRIVATE KEY") {
			t.Fatal("a private key is not sealed")
		}
	}

	// The approval probes again; a cancelled change needs no new key on the server.
	f.server.NewHostKey(t)
	approve := "/api/watchet/hub/backups/targets/" + proposed.ID + "/approve"
	expectStatus(t, f.seed.Adm.Do("POST", approve, nil, apptest.Confirm("backup.target_approve", proposed.ID)), 422, "probe_failed")
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/cancel", nil), 200, "")
	if again := f.sshKey(t); again != public {
		t.Fatalf("the key after a cancelled change = %q, want %q", again, public)
	}
}

func TestS19_TGT_4_AFailedProbeNamesItsStep(t *testing.T) {
	f := newServerFixture(t)
	for _, tc := range []struct {
		step, code string
		breaks     func(*sftptest.Behavior)
	}{
		{"login", "denied", func(b *sftptest.Behavior) { b.Password = "another" }},
		{"sftp", "no_sftp", func(b *sftptest.Behavior) { b.NoSFTP = true }},
		{"folder", "denied", func(b *sftptest.Behavior) { b.ReadOnly = true }},
		{"put", "full", func(b *sftptest.Behavior) { b.Full, b.FreeBytes = true, 1 }},
	} {
		f.server.Set(func(b *sftptest.Behavior) {
			*b = sftptest.Behavior{Password: serverPassword, FreeBytes: 50 << 30, TotalBytes: 100 << 30}
			tc.breaks(b)
		})
		failed := string(f.propose(t, f.onServer(nil), 422, "probe_failed").Body())
		if !strings.Contains(failed, `"`+tc.step+`"`) || !strings.Contains(failed, `"`+tc.code+`"`) || strings.Contains(failed, serverPassword) {
			t.Fatalf("%s: %s", tc.step, failed)
		}
	}
	f.blocked.Store(true)
	if failed := string(f.propose(t, f.onServer(nil), 422, "probe_failed").Body()); !strings.Contains(failed, `"connect"`) || !strings.Contains(failed, `"blocked"`) {
		t.Fatalf("a refused address: %s", failed)
	}
	if n := f.hub.Read(t, "SELECT count(*) n FROM backup_targets")[0]["n"]; n != int64(0) {
		t.Fatalf("failed probes stored %v targets", n)
	}
	if entries, err := os.ReadDir(f.file()); err != nil && !errors.Is(err, fs.ErrNotExist) || len(entries) != 0 {
		t.Fatalf("failed probes left %v, %v", entries, err)
	}
}

func TestS19_TGT_5_S19_TGT_6_S19_API_1_StorageChangesInAnyOrder(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	hubRepo := fixtureRepo(t, f.storageFixture)
	f.move(t, f.onServer(nil))
	first := fixtureRepo(t, f.storageFixture)
	pack := nameOf("pack")
	f.do(t, "POST", "data/"+pack, strings.NewReader("pack"), 200)
	repos := f.repos(t)
	if !repos[hubRepo].Frozen || repos[first].Frozen || repos[first].Target != "sftp" || repos[first].Storage != "sftp" || repos[first].Location != first {
		t.Fatalf("repositories on the server = %+v", repos)
	}
	f.move(t, f.ownBucket(s3test.SecretKey))
	frozen := []string{"Authorization", repoReadToken(t, f.storageFixture, first, nil)}
	if raw, _ := f.do(t, "GET", "data/"+pack, nil, 200, frozen...); string(raw) != "pack" {
		t.Fatalf("a dump on the frozen server = %q", raw)
	}
	f.move(t, f.onServer(nil))
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != "config one" || !f.repos(t)[first].Frozen {
		t.Fatalf("back on the server: config %q, repositories %+v", raw, f.repos(t))
	}
	f.do(t, "GET", "data/"+pack, nil, 404)
	f.do(t, "GET", "data/"+pack, nil, 200, frozen...)

	manager, _ := f.targets(t, f.seed.Dev)
	member, _ := f.targets(t, f.seed.Obs)
	if manager.Host == "" || manager.HostFingerprint == "" || manager.FreeBytes == nil {
		t.Fatalf("a manager sees %+v", manager)
	}
	if member.Name != "NAS" || member.Kind != "sftp" || member.FreeBytes == nil {
		t.Fatalf("a member sees %+v", member)
	}
	hidden := *member
	hidden.ID, hidden.Kind, hidden.Name, hidden.FreeBytes, hidden.TotalBytes, hidden.SpaceMS = "", "", "", nil, nil, nil
	if hidden != (serverView{}) {
		t.Fatalf("a member sees the server's settings: %+v", hidden)
	}
	port := fmt.Sprint(f.server.Port)
	if reason := f.m.spy.reason("backup_target_applied"); !strings.Contains(reason, `SFTP storage "NAS"`) || strings.Contains(reason, port) {
		t.Fatalf("the workspace's notice = %q", reason)
	}
	if reason := f.m.spy.reason("backup_target_review"); !strings.Contains(reason, port) || !strings.Contains(reason, serverPath) {
		t.Fatalf("the hub admins' alert = %q", reason)
	}
	audit := string(expectStatus(t, f.seed.Obs.Do("GET", strings.TrimSuffix(f.base, "/backups")+"/audit?action=backup_target.", nil), 200, "").Body())
	if !strings.Contains(audit, "backup_target.apply") || strings.Contains(audit, serverPath) || strings.Contains(audit, sftptest.User) {
		t.Fatalf("the workspace's audit log = %s", audit)
	}

	f.move(t, map[string]any{"kind": "hub"})
	if back := fixtureRepo(t, f.storageFixture); back != hubRepo {
		t.Fatalf("back on the hub: repository %s, want %s", back, hubRepo)
	}
	f.sshKey(t)
	f.hub.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason='server_deleted' WHERE archived_ms IS NULL")
	if err := f.m.storage.PurgeWorkspace(t.Context(), f.seed.W.ID); err != nil {
		t.Fatal(err)
	}
	left := f.hub.Read(t, "SELECT (SELECT count(*) FROM backup_targets WHERE secret_key IS NOT NULL) secrets,(SELECT count(*) FROM backup_ssh_keys) keys")[0]
	if left["secrets"] != int64(0) || left["keys"] != int64(0) || !exists(f.file(first, "config")) {
		t.Fatalf("after the purge: %v", left)
	}
}

// A server that is asked with a wrong password again and again blocks the hub's address.
func TestS19_CON_2_RefusedLoginIsNotRepeated(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	before := f.server.SignIns.Load()
	f.server.Set(func(b *sftptest.Behavior) { b.Password = "rotated" })
	f.server.Drop()
	waitPolicy(t, func() bool {
		current, _ := f.targets(t, f.seed.Dev)
		return f.status(t, "GET", "config") == 503 && current.Error == "denied"
	})
	refused := f.server.SignIns.Load() - before
	for range 5 {
		f.do(t, "GET", "config", nil, 503)
	}
	if err := reconcileRepositories(t, f.hub); err == nil || !strings.Contains(err.Error(), "refused the sign-in") {
		t.Fatalf("reconcile with the old password = %v", err)
	}
	if n := f.server.SignIns.Load() - before; refused == 0 || n != refused {
		t.Fatalf("%d sign-ins with the old password at first, %d after more requests", refused, n)
	}
	f.hub.Clock().Advance(10 * time.Minute)
	f.do(t, "GET", "config", nil, 503)
	if n := f.server.SignIns.Load() - before; n != 2*refused {
		t.Fatalf("%d sign-ins after the pause, want %d", n, 2*refused)
	}
	f.login(t, map[string]any{"auth": "password", "password": "rotated"}, 200, "")
	f.do(t, "GET", "config", nil, 200)
}

func TestS19_TGT_3_S19_TGT_7_S19_TGT_8_S19_TGT_9_S19_API_4_NewLoginAndHostKey(t *testing.T) {
	f := newServerFixture(t)
	f.login(t, map[string]any{"auth": "password", "password": serverPassword}, 409, "invalid_state")
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	frozen := fixtureRepo(t, f.storageFixture)
	f.move(t, map[string]any{"kind": "hub"})
	f.move(t, f.onServer(nil))
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/login", map[string]any{"auth": "password", "password": "x"}), 403, "confirm_required")
	for _, body := range []map[string]any{{}, {"auth": "password"}, {"auth": "key", "password": "x"}, {"host_key": "x"}} {
		f.login(t, body, 400, "validation")
	}
	if response := f.seed.Dev.Do("POST", f.base+"/target/login", map[string]any{"auth": "password", "password": "x", "host": "other.example.com"},
		apptest.Confirm("backup.target_key", f.seed.W.ID)); response.Status() != 400 {
		t.Fatalf("a login that moves the storage = %d", response.Status())
	}

	failing := func(class string) {
		t.Helper()
		f.server.Drop()
		waitPolicy(t, func() bool {
			current, _ := f.targets(t, f.seed.Dev)
			return f.status(t, "GET", "config") == 503 && current.Error == class && current.ErrorMS != nil
		})
		if member, _ := f.targets(t, f.seed.Obs); member.Error != "" || member.ErrorMS != nil {
			t.Fatalf("a member sees the error %+v", member)
		}
	}
	working := func() {
		t.Helper()
		f.do(t, "GET", "config", nil, 200)
		if current, _ := f.targets(t, f.seed.Dev); current.Error != "" || current.ErrorMS != nil {
			t.Fatalf("the error stays after a request that worked: %+v", current)
		}
	}
	f.server.Set(func(b *sftptest.Behavior) { b.Password = "rotated" })
	failing("denied")
	f.login(t, map[string]any{"auth": "password", "password": "wrong"}, 422, "probe_failed")
	f.do(t, "GET", "config", nil, 503)
	if body := string(f.login(t, map[string]any{"auth": "password", "password": "rotated"}, 200, "").Body()); strings.Contains(body, "rotated") {
		t.Fatalf("the answer carries the password: %s", body)
	}
	working()

	f.server.NewHostKey(t)
	failing("host_key")
	var change targetView
	f.propose(t, map[string]any{"kind": "hub"}, 201, "").Decode(&change)
	f.approveDue(t, change.ID)
	f.applyFails(t, change.ID, "old_host_key")
	if n := f.hub.Read(t, "SELECT count(*) n FROM backup_repos WHERE unreadable_since_ms IS NOT NULL")[0]["n"]; n != int64(0) {
		t.Fatal("a changed host key counts as an unreadable repository")
	}
	expectStatus(t, f.seed.Dev.Do("POST", f.base+"/target/cancel", nil), 200, "")
	f.login(t, map[string]any{"host_key": f.server.HostKey()}, 200, "")
	if current, _ := f.targets(t, f.seed.Dev); current.Error != "" {
		t.Fatalf("the error stays after the new key was accepted: %+v", current)
	}
	working()
	f.do(t, "GET", "config", nil, 200, "Authorization", repoReadToken(t, f.storageFixture, frozen, nil))

	// Another member saves a new password while this one's host key is probed: both stay.
	f.server.NewHostKey(t)
	first := true
	f.server.Set(func(b *sftptest.Behavior) {
		b.Listing = func(string) {
			if !first {
				return
			}
			first = false
			f.server.Set(func(b *sftptest.Behavior) { b.Password = "newer" })
			f.login(t, map[string]any{"auth": "password", "password": "newer", "host_key": f.server.HostKey()}, 200, "")
		}
	})
	f.login(t, map[string]any{"host_key": f.server.HostKey()}, 200, "")
	f.server.Set(func(b *sftptest.Behavior) { b.Listing = nil })
	f.server.Drop()
	waitPolicy(t, func() bool { return f.status(t, "GET", "config") == 200 })

	public := f.sshKey(t)
	f.server.Set(func(b *sftptest.Behavior) { b.Password, b.PublicKey = "", public })
	var replaced serverView
	f.login(t, map[string]any{"auth": "key"}, 200, "").Decode(&replaced)
	if replaced.Auth != "key" || replaced.PublicKey != public {
		t.Fatalf("the sign-in with a key = %+v", replaced)
	}
	f.server.Drop()
	waitPolicy(t, func() bool { return f.status(t, "GET", "config") == 200 })
	if next := f.sshKey(t); next == public {
		t.Fatal("a used key is offered again")
	}
	rows := f.hub.Read(t, `SELECT (SELECT count(*) FROM audit_log WHERE action='backup_target.key') keys,
(SELECT count(*) FROM audit_log WHERE action='backup_target.host_key') hosts,
(SELECT count(*) FROM audit_log WHERE meta LIKE '%rotated%' OR meta LIKE '%newer%' OR meta LIKE '%ssh-ed25519%') leaks`)[0]
	if rows["keys"] != int64(3) || rows["hosts"] != int64(2) || rows["leaks"] != int64(0) || f.m.spy.count("backup_target_key_replaced") != 5 {
		t.Fatalf("audit = %v, %d notices", rows, f.m.spy.count("backup_target_key_replaced"))
	}
}

func TestS19_SPC_1_S19_SPC_2_FreeSpaceAlert(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	opened, resolved := 0, f.m.spy.count("resolved:"+lowSpace)
	check := func(name string, alert bool, free any, change func(*sftptest.Behavior)) {
		t.Helper()
		f.server.Set(change)
		runHousekeeping(t, f.hub, "backups_reconcile")
		if rows := f.hub.Read(t, "SELECT free_bytes FROM backup_targets WHERE state='active'"); rows[0]["free_bytes"] != free {
			t.Fatalf("%s: free bytes = %v, want %v", name, rows[0]["free_bytes"], free)
		}
		if alert {
			opened++
		} else {
			resolved++
		}
		if o, r := f.m.spy.count(lowSpace), f.m.spy.count("resolved:"+lowSpace); o != opened || r != resolved {
			t.Fatalf("%s: %d opened, %d resolved, want %d and %d", name, o, r, opened, resolved)
		}
	}
	check("low", true, int64(9<<30), func(b *sftptest.Behavior) { b.FreeBytes = 9 << 30 })
	if reason := f.m.spy.reason(lowSpace); reason != fmt.Sprintf(`SFTP storage "NAS" has %d of %d bytes free`, 9<<30, 100<<30) {
		t.Fatalf("reason = %q", reason)
	}
	check("a tenth", false, int64(10<<30), func(b *sftptest.Behavior) { b.FreeBytes = 10 << 30 })
	check("low again", true, int64(4096), func(b *sftptest.Behavior) { b.FreeBytes = 4096 })

	// The extension is told when a session starts, so the next check opens one.
	f.server.Set(func(b *sftptest.Behavior) { b.NoSpaceInfo = true })
	f.server.Drop()
	waitPolicy(t, func() bool { return f.status(t, "GET", "config") == 200 })
	check("unknown", false, nil, func(*sftptest.Behavior) {})
	if current, _ := f.targets(t, f.seed.Obs); current.FreeBytes != nil || current.TotalBytes != nil {
		t.Fatalf("unknown space = %+v", current)
	}

	// The storage that is no longer the current one is no problem of the workspace.
	f.server.Set(func(b *sftptest.Behavior) { b.NoSpaceInfo, b.FreeBytes = false, 4096 })
	f.server.Drop()
	waitPolicy(t, func() bool { return f.status(t, "GET", "config") == 200 })
	check("low before the change", true, int64(4096), func(*sftptest.Behavior) {})
	f.move(t, map[string]any{"kind": "hub"})
	if r := f.m.spy.count("resolved:" + lowSpace); r != resolved+1 {
		t.Fatalf("a change of the storage resolved %d alerts", r-resolved)
	}
}

// A server that stopped answering delays neither the hub's own repositories nor the job.
func TestS19_STO_5_S19_SPC_1_AServerOutOfReachKeepsItsLastValues(t *testing.T) {
	f := newServerFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	f.blocked.Store(true)
	f.server.Drop()
	waitPolicy(t, func() bool { return f.status(t, "GET", "config") == 503 })
	waitPolicy(t, func() bool { return !errors.Is(f.hub.RunJob("backups_reconcile"), jobs.ErrRunning) })
	if current, _ := f.targets(t, f.seed.Dev); current.FreeBytes == nil || *current.FreeBytes != 50<<30 || current.Error != "blocked" {
		t.Fatalf("after a check without a connection: %+v", current)
	}
}
