package backups_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

const hubPrefix = "dumps/"

// bucketModule is the housekeeping fixture with a hub bucket (an empty bucket keeps the dumps on the disk) and
// workspace buckets, on an in-memory S3 server unless config and http name another. dial reaches workspaces' SFTP
// servers.
type bucketModule struct {
	housekeepingModule
	dial   backups.WorkspaceDial
	s3     *s3test.Server
	config func(bucket string) s3.Config
	http   *http.Client
	bucket string
	clock  atomic.Value
	// trashDays 0 is a week.
	trashDays int
}

func (m *bucketModule) now() time.Time { return m.clock.Load().(clock.Clock).Now() }

func (m *bucketModule) Register(a *app.App, r *httpx.Router) error {
	m.clock.Store(a.Clock)
	if err := m.housekeepingModule.Register(a, r); err != nil {
		return err
	}
	if m.bucket != "" {
		days := m.trashDays
		if days == 0 {
			days = 7
		}
		m.storage.UseHubBucket(backups.HubBucket{S3: m.config(m.bucket), Prefix: hubPrefix, HTTP: m.http, TrashDays: days})
	}
	m.storage.UseTargets(a.Keys, func(context.Context, string) (*http.Client, error) { return m.http, nil })
	if m.dial != nil {
		m.storage.UseServers(m.dial)
	}
	return m.service.RegisterBuckets(a.Jobs)
}

func newBucketFixture(t *testing.T, bucket, versioning string, lock *s3.LockConfig) (storageFixture, *bucketModule) {
	t.Helper()
	m := &bucketModule{bucket: bucket}
	m.s3 = s3test.New(m.now)
	t.Cleanup(m.s3.Close)
	m.s3.AddBucket("hub", versioning, lock)
	m.config, m.http = m.s3.Config, m.s3.Client()
	return startBucketFixture(t, m, 14), m
}

func startBucketFixture(t *testing.T, m *bucketModule, minKeepDays int) storageFixture {
	t.Helper()
	m.dir, m.minKeepDays, m.spy, m.free = t.TempDir(), minKeepDays, &backupAlertSpy{}, &atomic.Int64{}
	m.free.Store(50 << 30)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(m))
	return enrollStorageFixture(t, h, m.dir)
}

func (m *bucketModule) key(f storageFixture, path string) string {
	return hubPrefix + f.server + "/" + path
}

func (m *bucketModule) client(t *testing.T) *s3.Client {
	t.Helper()
	client, err := s3.New(m.config("hub"), m.http, m.now)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func putObject(t *testing.T, client *s3.Client, key, data string) {
	t.Helper()
	sum := sha256.Sum256([]byte(data))
	digest := s3.NewMD5()
	digest.Write([]byte(data))
	if _, err := client.Put(t.Context(), key, strings.NewReader(data), int64(len(data)), s3.PutOptions{SHA256: sum[:], MD5: digest.Sum(nil)}); err != nil {
		t.Fatal(err)
	}
}

func dataPath(name string) string { return "data/" + name[:2] + "/" + name }

func fixtureRepo(t *testing.T, f storageFixture) string {
	t.Helper()
	return f.hub.Read(t, "SELECT id FROM backup_repos WHERE server_id=? AND archived_ms IS NULL", f.server)[0]["id"].(string)
}

// repoReadCredentials is a read token of a repository, as restic's REST user name and password.
func repoReadCredentials(t *testing.T, f storageFixture, repo string, asOf *int64) (user, password string) {
	t.Helper()
	token, hash := auth.NewToken("wtr_")
	id := db.NewID(f.hub.Clock())
	now := f.hub.Clock().Now()
	f.hub.Exec(t, `INSERT INTO backup_read_tokens(id,repo_id,token_hash,created_ms,expires_ms,as_of_ms) VALUES (?,?,?,?,?,?)`,
		id, repo, hash[:], now.UnixMilli(), now.Add(time.Hour).UnixMilli(), asOf)
	return "read-" + id, token
}

func repoReadToken(t *testing.T, f storageFixture, repo string, asOf *int64) string {
	t.Helper()
	user, password := repoReadCredentials(t, f, repo, asOf)
	return readTokenHeader(user + " " + password)
}

func openWindow(t *testing.T, f storageFixture, m *bucketModule) {
	t.Helper()
	connectPolicyAgent(t, f, &m.policyModule)
	if _, err := m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{TimeoutS: 14400, Redeliver: true}); err != nil {
		t.Fatal(err)
	}
}

func listNames(t *testing.T, f storageFixture, kind string, headers ...string) []string {
	t.Helper()
	raw, _ := f.do(t, "GET", kind+"/", nil, 200, headers...)
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		t.Fatalf("%s list = %s", kind, raw)
	}
	return names
}

func TestS14_HUB_3_S14_STO_1_S14_STO_2_S14_STO_3_S14_STO_4_S14_STO_8_HubBucketOperations(t *testing.T) {
	f, m := newBucketFixture(t, "hub", "Enabled", nil)
	f.do(t, "POST", "?create=true", nil, 200)
	rows := f.hub.Read(t, "SELECT storage,location FROM backup_repos WHERE server_id=?", f.server)
	if len(rows) != 1 || rows[0]["storage"] != "bucket" || rows[0]["location"] != f.server {
		t.Fatalf("repository rows = %v", rows)
	}
	if _, err := os.Stat(filepath.Join(f.root, "restic", f.server)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a bucket repository has a disk directory: %v", err)
	}
	f.do(t, "HEAD", "config", nil, 404)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	f.do(t, "POST", "config", strings.NewReader("alternate"), 403)
	if raw, headers := f.do(t, "GET", "config", nil, 200); string(raw) != "config" || headers.Get("Content-Length") != "6" {
		t.Fatalf("config = %q, %v", raw, headers)
	}
	name := nameOf("sample")
	puts := m.s3.Requests("PUT")
	for range 2 {
		f.do(t, "POST", "data/"+name, strings.NewReader("sample"), 200)
	}
	f.do(t, "POST", "data/"+nameOf("other"), strings.NewReader("bad hash"), 400)
	if got := m.s3.Requests("PUT"); got != puts+1 {
		t.Fatalf("PUT requests = %d, want %d", got, puts+1)
	}
	object, ok := m.s3.Current("hub", m.key(f, dataPath(name)))
	received := strconv.FormatInt(f.hub.Clock().Now().UnixMilli(), 10)
	if !ok || string(object.Data) != "sample" || object.Metadata["watchet-received"] != received || object.Lock != nil {
		t.Fatalf("stored object = %+v, %t", object, ok)
	}
	if entries, err := os.ReadDir(filepath.Join(f.root, "restic-spool")); err != nil || len(entries) != 0 {
		t.Fatalf("spool = %v, %v", entries, err)
	}
	client := m.client(t)
	for _, stray := range []string{"data/zz/" + name, "data/" + name, "data/" + name[:2] + "/short"} {
		putObject(t, client, m.key(f, stray), "x")
	}
	raw, _ := f.do(t, "GET", "data/", nil, 200, "Accept", "application/vnd.x.restic.rest.v2")
	var packs []struct {
		Name string
		Size int
	}
	if json.Unmarshal(raw, &packs) != nil || len(packs) != 1 || packs[0].Name != name || packs[0].Size != 6 {
		t.Fatalf("v2 list = %s", raw)
	}
	if raw, _ := f.do(t, "GET", "data/"+name, nil, 206, "Range", "bytes=1-2"); string(raw) != "am" {
		t.Fatalf("range = %q", raw)
	}
	lock := nameOf("lock")
	f.do(t, "POST", "locks/"+lock, strings.NewReader("lock"), 200)
	for range 2 {
		f.do(t, "DELETE", "locks/"+lock, nil, 200)
	}
	if versions := m.s3.Versions("hub", m.key(f, "locks/")); len(versions) != 0 {
		t.Fatalf("a deleted lock left %d versions or markers", len(versions))
	}
	snapshot := nameOf("snapshot")
	f.do(t, "POST", "snapshots/"+snapshot, strings.NewReader("snapshot"), 200)
	f.hub.Clock().Advance(15 * 24 * time.Hour)
	openWindow(t, f, m)
	f.do(t, "DELETE", "snapshots/"+snapshot, nil, 200)
	versions := m.s3.Versions("hub", m.key(f, "snapshots/"))
	if len(versions) != 2 || !versions[0].DeleteMarker || string(versions[1].Data) != "snapshot" {
		t.Fatalf("snapshot versions = %+v", versions)
	}
	f.do(t, "GET", "snapshots/"+snapshot, nil, 404)
	runHousekeeping(t, f.hub, "backups_reconcile")
	counters := f.hub.Read(t, "SELECT used_bytes,trash_bytes FROM backup_repos WHERE server_id=?", f.server)[0]
	if counters["used_bytes"] != int64(5*4096) || counters["trash_bytes"] != int64(4096) {
		t.Fatalf("counters = %v", counters)
	}
	m.s3.SetFail(func(*http.Request) int { return http.StatusInternalServerError })
	if _, headers := f.do(t, "GET", "config", nil, 503); headers.Get("Retry-After") != "5" {
		t.Fatalf("failure headers = %v", headers)
	}
	m.s3.SetFail(nil)
	f.do(t, "GET", "config", nil, 200)
}

func TestS14_STO_5_S14_STO_6_S14_STO_9_S14_LCK_1_S14_LCK_2_S14_LCK_3_S14_LCK_4_TrashViewAndObjectLock(t *testing.T) {
	t.Parallel()
	f, m := newBucketFixture(t, "hub", "Enabled", &s3.LockConfig{Enabled: true})
	h := f.hub
	start := h.Clock().Now()
	f.do(t, "POST", "?create=true", nil, 200)
	repo := fixtureRepo(t, f)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	before, after := nameOf("before"), nameOf("after")
	f.do(t, "POST", "snapshots/"+before, strings.NewReader("before"), 200)
	object, _ := m.s3.Current("hub", m.key(f, "snapshots/"+before))
	if until := start.AddDate(0, 0, 14); object.Lock == nil || object.Lock.Mode != "GOVERNANCE" ||
		object.Lock.Until.Before(until.Add(-time.Second)) || object.Lock.Until.After(until.Add(time.Minute)) {
		t.Fatalf("upload lock = %+v", object.Lock)
	}
	lock := nameOf("lock")
	f.do(t, "POST", "locks/"+lock, strings.NewReader("lock"), 200)
	if object, _ := m.s3.Current("hub", m.key(f, "locks/"+lock)); object.Lock != nil {
		t.Fatalf("a restic lock file is under Object Lock: %+v", object.Lock)
	}
	f.do(t, "DELETE", "locks/"+lock, nil, 200)
	at := h.Clock().Now().UnixMilli()
	h.Clock().Advance(24 * time.Hour)
	f.do(t, "POST", "snapshots/"+after, strings.NewReader("after"), 200)
	client := m.client(t)
	if err := client.Delete(t.Context(), m.key(f, "snapshots/"+before), ""); err != nil {
		t.Fatal(err)
	}
	token := repoReadToken(t, f, repo, &at)
	if names := listNames(t, f, "snapshots", "Authorization", token); len(names) != 1 || names[0] != before {
		t.Fatalf("point-in-time snapshots = %v", names)
	}
	if raw, _ := f.do(t, "GET", "snapshots/"+before, nil, 200, "Authorization", token); string(raw) != "before" {
		t.Fatalf("point-in-time content = %q", raw)
	}
	f.do(t, "GET", "snapshots/"+after, nil, 404, "Authorization", token)
	if names := listNames(t, f, "snapshots"); len(names) != 1 || names[0] != after {
		t.Fatalf("current snapshots = %v", names)
	}
	day := h.Clock().Now().UTC().Format("2006-01-02")
	days, err := m.storage.ListTrash(t.Context(), repo)
	if err != nil || len(days) != 1 || days[0] != (backups.TrashDay{Day: day, Files: 1, Bytes: 6}) {
		t.Fatalf("trash days = %+v, %v", days, err)
	}
	if restored, err := m.storage.RestoreTrash(t.Context(), f.server, day); err != nil || restored.Moved != 1 {
		t.Fatalf("restore = %+v, %v", restored, err)
	}
	if names := listNames(t, f, "snapshots"); len(names) != 2 {
		t.Fatalf("restored snapshots = %v", names)
	}
	if err := client.Delete(t.Context(), m.key(f, "snapshots/"+before), ""); err != nil {
		t.Fatal(err)
	}
	prune := func() {
		t.Helper()
		h.AwaitHourlyMetrics(t)
		runHousekeeping(t, h, "maintenance_hourly")
	}
	h.Clock().Advance(start.AddDate(0, 0, 9).Sub(h.Clock().Now()))
	prune()
	if versions := m.s3.Versions("hub", m.key(f, "snapshots/"+before)); len(versions) != 2 {
		t.Fatalf("a locked trash version was pruned: %+v", versions)
	}
	runHousekeeping(t, h, "backups_lock")
	extended := h.Clock().Now().AddDate(0, 0, 14)
	if object, _ := m.s3.Current("hub", m.key(f, "config")); object.Lock == nil || object.Lock.Until.Before(extended.Add(-time.Second)) {
		t.Fatalf("config lock was not extended: %+v", object.Lock)
	}
	if rows := h.Read(t, "SELECT lock_extended_ms FROM backup_repos WHERE id=?", repo); rows[0]["lock_extended_ms"] == nil {
		t.Fatal("lock extension was not recorded")
	}
	h.Clock().Advance(start.AddDate(0, 0, 15).Add(time.Hour).Sub(h.Clock().Now()))
	prune()
	if versions := m.s3.Versions("hub", m.key(f, "snapshots/"+before)); len(versions) != 0 {
		t.Fatalf("expired trash was kept: %+v", versions)
	}
	h.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason='server_deleted' WHERE id=?", repo)
	if err := m.storage.PurgeRepository(t.Context(), repo); err == nil || !strings.Contains(err.Error(), "still under Object Lock") {
		t.Fatalf("purge of locked objects = %v", err)
	}
	if rows := h.Read(t, "SELECT id FROM backup_repos WHERE id=?", repo); len(rows) != 1 {
		t.Fatal("purge removed the row while objects are locked")
	}
	h.Clock().Advance(extended.Add(time.Hour).Sub(h.Clock().Now()))
	if err := m.storage.PurgeRepository(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	if versions := m.s3.Versions("hub", hubPrefix+f.server+"/"); len(versions) != 0 {
		t.Fatalf("purge left %d versions", len(versions))
	}
}

func TestS14_HUB_4_BucketThatLosesVersioningKeepsItsDumps(t *testing.T) {
	const kind = "backup_bucket_unversioned"
	f, m := newBucketFixture(t, "hub", "Enabled", nil)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	index, lock := nameOf("index"), nameOf("lock")
	f.do(t, "POST", "index/"+index, strings.NewReader("index"), 200)
	openWindow(t, f, m)
	check := func(advance time.Duration) {
		t.Helper()
		f.hub.Clock().Advance(advance)
		runHousekeeping(t, f.hub, "backups_hub_bucket")
	}
	check(0) // the first run after a start tells that versioning is on
	resolved := m.spy.count("resolved:" + kind)
	m.s3.SetVersioning("hub", "Suspended")
	m.s3.SetFail(func(*http.Request) int { return http.StatusInternalServerError })
	check(time.Hour)
	if status := m.storage.HubBucketStatus(); !status.OK || status.Error != "" {
		t.Fatalf("a bucket that does not answer = %+v", status)
	}
	m.s3.SetFail(nil)
	check(time.Minute)
	for range 2 { // a restart changes nothing
		if status := m.storage.HubBucketStatus(); !status.OK || status.Error == "" {
			t.Fatalf("status without versioning = %+v", status)
		}
		f.do(t, "DELETE", "index/"+index, nil, 403)
		f.do(t, "POST", "locks/"+lock, strings.NewReader("lock"), 200)
		f.do(t, "DELETE", "locks/"+lock, nil, 200)
		f.do(t, "GET", "index/"+index, nil, 200)
		f.hub.Restart()
	}
	check(time.Minute)
	if n := m.spy.count(kind); n == 0 || m.spy.count("backup_unexpected_delete") != 0 {
		t.Fatalf("%d alerts about versioning, %d about deletes", n, m.spy.count("backup_unexpected_delete"))
	}
	if m.spy.count("resolved:"+kind) != resolved {
		t.Fatal("the incident was closed without versioning")
	}
	m.s3.SetVersioning("hub", "Enabled")
	f.hub.Restart() // the start sees the versioning, the incident is still open
	check(time.Minute)
	if m.spy.count("resolved:"+kind) == resolved {
		t.Fatal("the incident stays open with versioning on")
	}
	if status := m.storage.HubBucketStatus(); !status.OK || status.Error != "" {
		t.Fatalf("status with versioning again = %+v", status)
	}
	f.do(t, "DELETE", "index/"+index, nil, 200)
}

func TestS14_HUB_1_S14_LCK_1_S14_API_6_HubBucketCheck(t *testing.T) {
	f, m := newBucketFixture(t, "hub", "", nil)
	status := m.storage.HubBucketStatus()
	if status == nil || status.OK || status.Error != "versioning must be enabled on the hub backup bucket" || status.Bucket != "hub" || status.Prefix != hubPrefix {
		t.Fatalf("status = %+v", status)
	}
	if _, headers := f.do(t, "POST", "?create=true", nil, 503); headers.Get("Retry-After") != "60" {
		t.Fatalf("unchecked bucket headers = %v", headers)
	}
	// The refused server has the row of a repository now, but nothing in the bucket.
	if rows := f.hub.Read(t, "SELECT storage FROM backup_repos WHERE server_id=?", f.server); len(rows) != 1 || rows[0]["storage"] != "bucket" {
		t.Fatalf("repository rows = %v", rows)
	}
	runHousekeeping(t, f.hub, "backups_hub_bucket")
	f.do(t, "POST", "?create=true", nil, 503)
	m.s3.AddBucket("hub", "Enabled", &s3.LockConfig{Enabled: true, Mode: "COMPLIANCE", Days: 1})
	runHousekeeping(t, f.hub, "backups_hub_bucket")
	status = m.storage.HubBucketStatus()
	if !status.OK || status.Versioning != "Enabled" || status.LockMode != "COMPLIANCE" || status.LockDays != 14 {
		t.Fatalf("checked status = %+v", status)
	}
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	if object, _ := m.s3.Current("hub", m.key(f, "config")); object.Lock == nil || object.Lock.Mode != "COMPLIANCE" {
		t.Fatalf("config lock = %+v", object.Lock)
	}
}

func TestS14_HUB_2_RecordedBucketRefusesAnother(t *testing.T) {
	f, m := newBucketFixture(t, "hub", "Enabled", nil)
	m.s3.AddBucket("other", "Enabled", nil)
	endpoint := m.s3.URL
	start := func(bucket string) error {
		t.Helper()
		storage := backups.NewStorage(t.TempDir(), m.app.DB, m.app.Clock, m.app.Gateway)
		if bucket != "" {
			config := m.s3.Config(bucket)
			config.Endpoint = endpoint
			storage.UseHubBucket(backups.HubBucket{S3: config, Prefix: hubPrefix, HTTP: m.s3.Client(), TrashDays: 7})
		}
		return storage.Start(t.Context())
	}
	for _, bucket := range []string{"other", "hub"} {
		if err := start(bucket); err != nil {
			t.Fatalf("start with %s and no repositories: %v", bucket, err)
		}
	}
	f.do(t, "POST", "?create=true", nil, 200)
	for _, bucket := range []string{"other", ""} {
		if err := start(bucket); err == nil || !strings.Contains(err.Error(), "backup repositories are in bucket hub at") {
			t.Fatalf("start with %q = %v", bucket, err)
		}
	}
	if err := start("hub"); err != nil {
		t.Fatal(err)
	}
	endpoint = strings.ToUpper(m.s3.URL[:4]) + m.s3.URL[4:] + "/"
	if err := start("hub"); err != nil {
		t.Fatalf("start with the endpoint %s written another way: %v", endpoint, err)
	}
}

func TestS14_MOV_1_S14_MOV_4_DamagedDiskFileHoldsUpNothingElse(t *testing.T) {
	f, m := newBucketFixture(t, "", "Enabled", nil)
	h := f.hub
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	name := nameOf("disk-data")
	f.do(t, "POST", "data/"+name, strings.NewReader("disk-data"), 200)
	first := fixtureRepo(t, f)
	h.Clock().Advance(time.Second)
	g := f
	g.server, g.token = h.Enroll(t, f.seed.W.Slug)
	g.do(t, "POST", "?create=true", nil, 200)
	g.do(t, "POST", "config", strings.NewReader("second config"), 200)
	second := fixtureRepo(t, g)
	if err := os.WriteFile(filepath.Join(f.root, "restic", f.server, dataPath(name)), []byte("disk-rots"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.bucket = "hub"
	h.Restart()
	for range 3 {
		runHousekeeping(t, h, "backups_move")
	}
	if versions := m.s3.Versions("hub", m.key(f, dataPath(name))); len(versions) != 1 {
		t.Fatalf("the damaged file was stored %d times", len(versions))
	}
	for _, id := range []string{first, second} {
		if rows := h.Read(t, "SELECT storage FROM backup_repos WHERE id=?", id); rows[0]["storage"] != "bucket" {
			t.Fatalf("repository %s is in %v", id, rows[0]["storage"])
		}
	}
	const kind = "backup_files_damaged"
	if n, reason := m.spy.count(kind), m.spy.reason(kind); n != 1 || !strings.Contains(reason, dataPath(name)) {
		t.Fatalf("%d notices about the damaged file, the last: %s", n, reason)
	}
}

func TestS14_MOV_1_S14_MOV_2_S14_MOV_3_S14_MOV_4_S14_MOV_5_S14_MOV_6_DiskMovesToHubBucket(t *testing.T) {
	f, m := newBucketFixture(t, "", "Enabled", nil)
	h := f.hub
	f.do(t, "POST", "?create=true", nil, 200)
	repo := fixtureRepo(t, f)
	files := map[string]string{"config": "config"}
	for _, kind := range []string{"keys", "snapshots", "index", "data"} {
		content := "disk-" + kind
		path := kind + "/" + nameOf(content)
		f.do(t, "POST", path, strings.NewReader(content), 200)
		if kind == "data" {
			path = dataPath(nameOf(content))
		}
		files[path] = content
	}
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	lock := nameOf("disk-lock")
	f.do(t, "POST", "locks/"+lock, strings.NewReader("disk-lock"), 200)
	uploaded := h.Clock().Now().UnixMilli()
	day := h.Clock().Now().UTC().Format("2006-01-02")
	trash := filepath.Join(f.root, "restic-trash", f.server, day, "index", nameOf("old"))
	if err := os.MkdirAll(filepath.Dir(trash), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trash, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.Clock().Advance(time.Second)
	g := f
	g.server, g.token = h.Enroll(t, f.seed.W.Slug)
	g.do(t, "POST", "?create=true", nil, 200)
	g.do(t, "POST", "config", strings.NewReader("second config"), 200)
	second := fixtureRepo(t, g)
	waiting := func(when string) {
		t.Helper()
		if rows := h.Read(t, "SELECT storage,move_state FROM backup_repos WHERE id=?", second); rows[0]["storage"] != "disk" ||
			rows[0]["move_state"] != nil {
			t.Fatalf("a second repository started moving %s: %v", when, rows)
		}
	}
	h.Clock().Advance(24 * time.Hour)
	m.bucket = "hub"
	h.Restart()
	if status, err := m.storage.MoveStatus(t.Context()); err != nil || status == nil || status.ReposLeft != 2 {
		t.Fatalf("move status before = %+v, %v", status, err)
	}
	dataKey := dataPath(nameOf("disk-data"))
	m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/data/") {
			return http.StatusInternalServerError
		}
		return 0
	})
	if err := h.RunJob("backups_move"); err == nil {
		t.Error("a move that could not read the bucket reports nothing")
	}
	m.s3.SetFail(nil)
	status, err := m.storage.MoveStatus(t.Context())
	if err != nil || status == nil || status.Error == "" || status.ErrorMS == nil || status.Current == nil || status.Current.Phase != "verifying" ||
		status.Current.FilesTotal != 6 {
		t.Fatalf("move status after a failed verification = %+v, %v", status, err)
	}
	rows := h.Read(t, "SELECT move_state FROM backup_repos WHERE id=?", repo)
	if rows[0]["move_state"] != "verifying" {
		t.Fatalf("move state = %v", rows)
	}
	object, ok := m.s3.Current("hub", m.key(f, dataKey))
	if !ok || string(object.Data) != "disk-data" || object.Metadata["watchet-received"] != strconv.FormatInt(uploaded, 10) {
		t.Fatalf("copied object = %+v, %t", object, ok)
	}
	during := nameOf("during-move")
	f.do(t, "POST", "data/"+during, strings.NewReader("during-move"), 200)
	if _, ok := m.s3.Current("hub", m.key(f, dataPath(during))); !ok {
		t.Fatal("an upload while moving did not go to the bucket")
	}
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != "config" {
		t.Fatalf("config while moving = %q", raw)
	}
	if names := listNames(t, f, "data"); len(names) != 2 {
		t.Fatalf("data while moving = %v", names)
	}
	f.do(t, "DELETE", "locks/"+lock, nil, 200)
	if _, err := os.Stat(filepath.Join(f.root, "restic", f.server, "locks", lock)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock on the disk = %v", err)
	}
	if versions := m.s3.Versions("hub", m.key(f, "locks/")); len(versions) != 0 {
		t.Fatalf("lock in the bucket = %+v", versions)
	}
	m.s3.Corrupt("hub", m.key(f, dataKey))
	runHousekeeping(t, h, "backups_move")
	if rows := h.Read(t, "SELECT storage FROM backup_repos WHERE id=?", repo); rows[0]["storage"] != "disk" {
		t.Fatal("a corrupt copy finished the move")
	}
	waiting("after a corrupt copy")
	late := nameOf("late-upload")
	latePath := filepath.Join(f.root, "restic", f.server, "data", late[:2], late)
	var landed atomic.Bool
	m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/data/") && landed.CompareAndSwap(false, true) {
			// An upload routed to the disk before the move began lands after the move listed the disk.
			if err := os.WriteFile(latePath, []byte("late-upload"), 0o600); err != nil {
				t.Error(err)
			}
		}
		return 0
	})
	runHousekeeping(t, h, "backups_move")
	m.s3.SetFail(nil)
	if rows := h.Read(t, "SELECT storage FROM backup_repos WHERE id=?", repo); rows[0]["storage"] != "disk" {
		t.Fatal("the move finished with a disk file it had not copied")
	}
	waiting("after a late upload")
	files[dataPath(late)] = "late-upload"
	for range 2 {
		runHousekeeping(t, h, "backups_move")
	}
	runHousekeeping(t, h, "backups_flush")
	rows = h.Read(t, "SELECT storage,location,move_state,move_started_ms,moved_ms,used_bytes FROM backup_repos WHERE id=?", repo)
	used := int64(4096)
	for _, content := range files {
		used += max(4096, int64(len(content)))
	}
	if r := rows[0]; r["storage"] != "bucket" || r["location"] != f.server || r["move_state"] != nil || r["move_started_ms"] == nil ||
		r["moved_ms"] == nil || r["used_bytes"] != used {
		t.Fatalf("moved repository = %v, want used %d", rows, used)
	}
	if _, err := os.Stat(filepath.Join(f.root, "restic", f.server)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("disk repository remained: %v", err)
	}
	for path, content := range files {
		if object, ok := m.s3.Current("hub", m.key(f, path)); !ok || !bytes.Equal(object.Data, []byte(content)) {
			t.Fatalf("bucket %s = %q, %t", path, object.Data, ok)
		}
	}
	if rows := h.Read(t, "SELECT storage FROM backup_repos WHERE id=?", second); rows[0]["storage"] != "bucket" {
		t.Fatalf("the second repository after the first = %v", rows)
	}
	if status, err := m.storage.MoveStatus(t.Context()); err != nil || status != nil {
		t.Fatalf("move status after = %+v, %v", status, err)
	}
	days, err := m.storage.ListTrash(t.Context(), repo)
	if err != nil || len(days) != 2 || days[0] != (backups.TrashDay{Day: day, Files: 1, Bytes: 3}) {
		t.Fatalf("trash after the move = %+v, %v", days, err)
	}
	if restored, err := m.storage.RestoreTrash(t.Context(), repo, day); err != nil || restored.Moved != 1 {
		t.Fatalf("restore after the move = %+v, %v", restored, err)
	}
	if object, ok := m.s3.Current("hub", m.key(f, "index/"+nameOf("old"))); !ok || string(object.Data) != "old" {
		t.Fatal("restored disk trash did not go to the bucket")
	}
	if _, err := os.Stat(trash); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restored trash file remained: %v", err)
	}
}

func TestS14_SHR_1_S14_SHR_2_S14_SHR_3_S14_STO_7_ShrinkAlertAndBucketReceipts(t *testing.T) {
	f, m := newBucketFixture(t, "hub", "Enabled", nil)
	f.do(t, "POST", "?create=true", nil, 200)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app")
	job := f.hub.Read(t, "SELECT id,shrink_alert FROM backup_jobs")[0]
	if job["shrink_alert"] != int64(1) {
		t.Fatalf("new job shrink_alert = %v", job["shrink_alert"])
	}
	workspace := schedulerWorkspace(t, f)
	run := 0
	succeed := func(size int64) string {
		t.Helper()
		run++
		snapshot := nameOf("snapshot-" + strconv.Itoa(run))
		f.do(t, "POST", "snapshots/"+snapshot, strings.NewReader("snapshot-"+strconv.Itoa(run)), 200)
		uploaded := f.hub.Clock().Now()
		f.hub.Clock().Advance(time.Second)
		started, _, err := m.service.RunNow(t.Context(), workspace, job["id"].(string), nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		if frame, err := agent.Receive(ctx); err != nil || frame.ID != started.CommandID {
			t.Fatalf("backup delivery: %+v %v", frame, err)
		}
		sendBackupResult(t, f, agent, started.CommandID, "backup.run", map[string]any{
			"ok": true, "dump_bytes": size, "added_bytes": 1, "duration_ms": 1, "log_tail": "",
			"snapshot": map[string]any{"id": snapshot, "short_id": snapshot[:8], "time": 1, "size": size, "file": "app.dump"},
		})
		waitPolicy(t, func() bool {
			got, err := backups.ReadRun(ctx, m.app.DB.Reader(), workspace, started.ID)
			return err == nil && got.Status == "success"
		})
		rows := f.hub.Read(t, "SELECT received_ms FROM backup_snapshots WHERE snapshot_id=?", snapshot)
		if len(rows) != 1 || rows[0]["received_ms"] != uploaded.UnixMilli() {
			t.Fatalf("snapshot receipt = %v, want %d", rows, uploaded.UnixMilli())
		}
		return snapshot
	}
	for _, size := range []int64{100, 120, 10} {
		succeed(size)
	}
	if n := m.spy.count("backup_shrunk"); n != 0 {
		t.Fatalf("shrink alert with two earlier runs: %d", n)
	}
	succeed(100)
	succeed(49)
	if n := m.spy.count("backup_shrunk"); n != 1 {
		t.Fatalf("shrink alerts = %d, want 1", n)
	}
	succeed(51)
	if n := m.spy.count("backup_shrunk"); n != 1 {
		t.Fatalf("a dump over half the median alerted: %d", n)
	}
	f.hub.Exec(t, "UPDATE backup_jobs SET shrink_alert=0")
	gone := succeed(1)
	if n := m.spy.count("backup_shrunk"); n != 1 {
		t.Fatalf("a job with the shrink alert off alerted: %d", n)
	}
	if err := m.client(t).Delete(t.Context(), m.key(f, "snapshots/"+gone), ""); err != nil {
		t.Fatal(err)
	}
	runHousekeeping(t, f.hub, "backups_reconcile")
	if rows := f.hub.Read(t, "SELECT present FROM backup_snapshots WHERE snapshot_id=?", gone); rows[0]["present"] != int64(0) {
		t.Fatalf("reconcile kept a deleted snapshot present: %v", rows)
	}
}

// Without Object Lock on the hub bucket, a refused delete of a version is a failure (a key that may not delete
// versions), not a lock to wait out (S14-LCK-4).
func TestS14_LCK_4_RefusedDeleteWithoutObjectLockFails(t *testing.T) {
	f, m := newBucketFixture(t, "hub", "Enabled", nil)
	f.do(t, "POST", "?create=true", nil, 200)
	repo := fixtureRepo(t, f)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	f.hub.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason='server_deleted' WHERE id=?", repo)
	m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodDelete && r.URL.Query().Has("versionId") {
			return http.StatusForbidden
		}
		return 0
	})
	err := m.storage.PurgeRepository(t.Context(), repo)
	m.s3.SetFail(nil)
	if err == nil || strings.Contains(err.Error(), "Object Lock") {
		t.Fatalf("purge with a refused delete = %v", err)
	}
}
