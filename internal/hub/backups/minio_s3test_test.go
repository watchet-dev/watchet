//go:build s3test

package backups_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

// The s3test suite (make itest-s3) runs the hub against MinIO in Docker (S14-A1…S14-A3).
const (
	minioImage    = "bitnamilegacy/minio:2025.7.23"
	minioUser     = "watchet-fixture"
	minioPassword = "watchet-fixture-secret-7"
	resticRepoPW  = "fixture-repository-password"
)

type minio struct {
	url   string
	creds s3.Credentials
}

// resign signs every request again at the real time: MinIO refuses the fixture clock of the hub.
type resign struct {
	base  http.RoundTripper
	creds s3.Credentials
}

func (r resign) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Del("Authorization")
	s3.Sign(clone, r.creds, req.Header.Get("X-Amz-Content-Sha256"), time.Now())
	return r.base.RoundTrip(clone)
}

func startMinIO(t *testing.T) minio {
	t.Helper()
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v: %s", args[0], err, out)
		}
		return strings.TrimSpace(string(out))
	}
	id := docker("run", "-d", "--rm", "--label", "watchet-it=1", "-p", "127.0.0.1::9000",
		"-e", "MINIO_ROOT_USER="+minioUser, "-e", "MINIO_ROOT_PASSWORD="+minioPassword, minioImage)
	t.Cleanup(func() { _ = exec.CommandContext(context.WithoutCancel(t.Context()), "docker", "rm", "-f", id).Run() })
	m := minio{url: "http://" + docker("port", id, "9000/tcp"), creds: s3.Credentials{
		AccessKeyID: minioUser, SecretAccessKey: minioPassword, Region: "us-east-1",
	}}
	deadline := time.Now().Add(time.Minute)
	for !strings.Contains(docker("logs", id), "Starting MinIO **") || !m.live(t) {
		if time.Now().After(deadline) {
			t.Fatal("MinIO did not start")
		}
		time.Sleep(250 * time.Millisecond)
	}
	return m
}

func (m minio) live(t *testing.T) bool {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, m.url+"/minio/health/live", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	return res.StatusCode == http.StatusOK
}

func (m minio) client() *http.Client {
	return &http.Client{Transport: resign{base: http.DefaultTransport, creds: m.creds}}
}

func (m minio) config(bucket string) s3.Config {
	return s3.Config{Endpoint: m.url, Region: "us-east-1", Bucket: bucket, AccessKeyID: minioUser, SecretAccessKey: minioPassword, PathStyle: true}
}

// createBucket makes a bucket; Object Lock turns versioning on with it.
func (m minio) createBucket(t *testing.T, name string, lock bool) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, m.url+"/"+name, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Amz-Content-Sha256", s3.PayloadHash(nil))
	if lock {
		req.Header.Set("X-Amz-Bucket-Object-Lock-Enabled", "true")
	}
	res, err := m.client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("create bucket %s: HTTP %d", name, res.StatusCode)
	}
}

func newMinIOFixture(t *testing.T, mi minio, bucket string, minKeepDays int) (storageFixture, *bucketModule) {
	t.Helper()
	m := &bucketModule{bucket: bucket, config: mi.config, http: mi.client()}
	return startBucketFixture(t, m, minKeepDays), m
}

// resticBucket runs restic on a repository straight in MinIO, with the bucket's own keys and nothing from the hub.
func resticBucket(t *testing.T, mi minio, repository string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), resticBinary(t), append([]string{"--json"}, args...)...)
	cmd.Env = []string{
		"RESTIC_REPOSITORY=s3:" + mi.url + "/" + repository, "AWS_ACCESS_KEY_ID=" + minioUser,
		"AWS_SECRET_ACCESS_KEY=" + minioPassword, "RESTIC_PASSWORD=" + resticRepoPW, "HOME=" + t.TempDir(), "TZ=UTC",
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("restic %s on %s: %v: %s", args[0], repository, err, out)
	}
	return out
}

func snapshotCount(t *testing.T, out []byte) int {
	t.Helper()
	var snapshots []json.RawMessage
	if err := json.Unmarshal(out, &snapshots); err != nil {
		t.Fatalf("snapshots = %s", out)
	}
	return len(snapshots)
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestS14_A1_ResticThroughHubBucketInMinIO(t *testing.T) {
	mi := startMinIO(t)
	mi.createBucket(t, "hub", true)
	f, m := newMinIOFixture(t, mi, "hub", 1)
	h := f.hub
	// Uploads are received two days back on the hub clock, past the one-day floor; MinIO stamps versions with its
	// own time, which the point-in-time view reads.
	h.Clock().Set(time.Now().Add(-48 * time.Hour))
	if status := m.storage.HubBucketStatus(); !status.OK || status.LockMode != "GOVERNANCE" || status.LockDays != 14 {
		t.Fatalf("hub bucket = %+v", status)
	}
	restic := fixtureRestic(t, f)
	run := func(args ...string) []byte { return restic(f.server, f.token, args...) }
	run("init")
	dir := t.TempDir()
	big, small := filepath.Join(dir, "big.bin"), filepath.Join(dir, "small.sql")
	writeResticFixture(t, big, 2<<20)
	for _, content := range []string{"first", "second", "third"} {
		writeFixture(t, small, content)
		run("backup", "--host", "fixture", big, small)
	}
	snapshots := resticFixtureSnapshots(t, run)
	if len(snapshots) != 3 {
		t.Fatalf("snapshots = %d", len(snapshots))
	}
	at := time.Now().UnixMilli()
	time.Sleep(1100 * time.Millisecond)
	h.Clock().Set(time.Now())
	openWindow(t, f, m)
	run("forget", snapshots[0].ID, "--prune")
	if left := resticFixtureSnapshots(t, run); len(left) != 2 {
		t.Fatalf("snapshots after forget = %d", len(left))
	}
	repo := fixtureRepo(t, f)
	user, password := repoReadCredentials(t, f, repo, &at)
	if n := snapshotCount(t, restic(user, password, "--no-lock", "snapshots")); n != 3 {
		t.Fatalf("point-in-time snapshots = %d", n)
	}
	target := t.TempDir()
	restic(user, password, "--no-lock", "restore", snapshots[0].ID, "--target", target)
	if data, err := os.ReadFile(filepath.Join(target, strings.TrimPrefix(small, "/"))); err != nil || string(data) != "first" {
		t.Fatalf("restored forgotten snapshot = %q, %v", data, err)
	}
	runHousekeeping(t, h, "backups_lock")
	if rows := h.Read(t, "SELECT lock_extended_ms FROM backup_repos WHERE id=?", repo); rows[0]["lock_extended_ms"] == nil {
		t.Fatal("lock extension did not run")
	}
	h.Clock().Advance(9 * 24 * time.Hour)
	h.AwaitHourlyMetrics(t)
	runHousekeeping(t, h, "maintenance_hourly")
	trash := 0
	if err := m.client(t).ListVersions(t.Context(), hubPrefix+f.server+"/", func(v s3.Version) error {
		if !v.Latest && !v.DeleteMarker {
			trash++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if trash == 0 {
		t.Fatal("trash pruning deleted versions under Object Lock")
	}
	h.Exec(t, "UPDATE backup_repos SET window_command_id=NULL,window_open_ms=NULL,window_close_ms=NULL,archived_ms=1,archived_reason='server_deleted' WHERE id=?", repo)
	if err := m.storage.PurgeRepository(t.Context(), repo); err == nil || !strings.Contains(err.Error(), "still under Object Lock") {
		t.Fatalf("purge of locked objects = %v", err)
	}
}

func TestS14_A2_DiskRepositoryMovesIntoMinIO(t *testing.T) {
	mi := startMinIO(t)
	mi.createBucket(t, "hub", true)
	f, m := newMinIOFixture(t, mi, "", 14)
	h := f.hub
	h.Clock().Set(time.Now())
	restic := fixtureRestic(t, f)
	run := func(args ...string) []byte { return restic(f.server, f.token, args...) }
	run("init")
	dir := t.TempDir()
	big, small := filepath.Join(dir, "big.bin"), filepath.Join(dir, "small.sql")
	writeResticFixture(t, big, 1<<20)
	writeFixture(t, small, "on the disk")
	run("backup", "--host", "fixture", big, small)
	repo := fixtureRepo(t, f)
	day := h.Clock().Now().UTC().Format("2006-01-02")
	trash := filepath.Join(f.root, "restic-trash", f.server, day, "index", nameOf("old"))
	if err := os.MkdirAll(filepath.Dir(trash), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, trash, "old")
	m.bucket = "hub"
	h.Restart()
	binary, cert := fixtureResticPaths(t, f)
	writeFixture(t, small, "during the move")
	backup := exec.CommandContext(t.Context(), binary, "--cacert", cert, "--json", "backup", "--host", "fixture", big, small)
	backup.Env = []string{
		"RESTIC_REPOSITORY=rest:" + f.url(), "RESTIC_REST_USERNAME=" + f.server, "RESTIC_REST_PASSWORD=" + f.token,
		"RESTIC_PASSWORD=" + resticRepoPW, "HOME=" + t.TempDir(), "TZ=UTC",
	}
	if err := backup.Start(); err != nil {
		t.Fatal(err)
	}
	moved := func() bool {
		return h.Read(t, "SELECT storage FROM backup_repos WHERE id=?", repo)[0]["storage"] == "bucket"
	}
	for range 3 {
		runHousekeeping(t, h, "backups_move")
	}
	if err := backup.Wait(); err != nil {
		t.Fatalf("backup during the move: %v", err)
	}
	for i := 0; i < 5 && !moved(); i++ {
		runHousekeeping(t, h, "backups_move")
	}
	if !moved() {
		status, err := m.storage.MoveStatus(t.Context())
		t.Fatalf("the move did not finish: %+v, %v", status, err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "restic", f.server)); !os.IsNotExist(err) {
		t.Fatalf("disk repository remained: %v", err)
	}
	resticBucket(t, mi, "hub/"+hubPrefix+f.server, "check", "--read-data", "--no-lock")
	if n := snapshotCount(t, resticBucket(t, mi, "hub/"+hubPrefix+f.server, "--no-lock", "snapshots")); n != 2 {
		t.Fatalf("snapshots in the bucket = %d", n)
	}
	if n := len(resticFixtureSnapshots(t, run)); n != 2 {
		t.Fatalf("snapshots through the hub = %d", n)
	}
	if days, err := m.storage.ListTrash(t.Context(), repo); err != nil || len(days) == 0 || days[0].Day != day {
		t.Fatalf("disk trash after the move = %+v, %v", days, err)
	}
}

func TestS14_A3_WorkspaceSwitchesToItsOwnMinIOBucket(t *testing.T) {
	mi := startMinIO(t)
	mi.createBucket(t, "hub", true)
	mi.createBucket(t, "own", false)
	f, m := newMinIOFixture(t, mi, "hub", 14)
	h := f.hub
	h.Clock().Set(time.Now())
	// The jump of the fixture clock to the real time ended the fixture's sessions.
	f.seed.Dev, f.seed.Adm = h.Login("dev@test.local", apptest.Password), h.Login(apptest.AdminEmail, apptest.Password)
	tf := targetFixture{f, m, "/api/watchet/w/" + f.seed.W.Slug + "/backups"}
	restic := fixtureRestic(t, f)
	run := func(args ...string) []byte { return restic(f.server, f.token, args...) }
	run("init")
	small := filepath.Join(t.TempDir(), "small.sql")
	writeFixture(t, small, "in the hub bucket")
	run("backup", "--host", "fixture", small)
	hubRepo := fixtureRepo(t, f)
	h.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	var proposed targetView
	tf.propose(t, map[string]any{
		"kind": "bucket", "name": "Own", "endpoint": mi.url, "bucket": "own", "prefix": "client",
		"access_key_id": minioUser, "secret_access_key": minioPassword,
	}, 201, "").Decode(&proposed)
	tf.approveAndApply(t, proposed.ID, false)
	writeFixture(t, small, "in the own bucket")
	run("backup", "--host", "fixture", small)
	ownRepo := fixtureRepo(t, f)
	if ownRepo == hubRepo {
		t.Fatal("the change kept the hub repository active")
	}
	if n := snapshotCount(t, resticBucket(t, mi, "own/client/"+ownRepo, "--no-lock", "snapshots")); n != 1 {
		t.Fatalf("snapshots in the own bucket = %d", n)
	}
	user, password := repoReadCredentials(t, f, hubRepo, nil)
	if n := snapshotCount(t, restic(user, password, "--no-lock", "snapshots")); n != 1 {
		t.Fatalf("snapshots of the frozen repository = %d", n)
	}
	target := t.TempDir()
	restic(user, password, "--no-lock", "restore", "latest", "--target", target)
	if data, err := os.ReadFile(filepath.Join(target, strings.TrimPrefix(small, "/"))); err != nil || string(data) != "in the hub bucket" {
		t.Fatalf("restore from the frozen repository = %q, %v", data, err)
	}
	var back targetView
	tf.propose(t, map[string]any{"kind": "hub"}, 201, "").Decode(&back)
	tf.approveAndApply(t, back.ID, false)
	if repo := fixtureRepo(t, f); repo != hubRepo {
		t.Fatalf("the return to the hub made repository %s instead of reusing %s", repo, hubRepo)
	}
	if n := len(resticFixtureSnapshots(t, run)); n != 1 {
		t.Fatalf("snapshots after the return = %d", n)
	}
}
