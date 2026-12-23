//go:build sftpserver

package backups_test

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/sftp/sftptest"
)

// serveOpenSSH hands SFTP sessions to OpenSSH's sftp-server.
func serveOpenSSH(t *testing.T) func(dir string, channel io.ReadWriter) {
	t.Helper()
	places := []string{"/usr/lib/openssh/sftp-server", "/usr/libexec/openssh/sftp-server", "/usr/libexec/sftp-server"}
	i := slices.IndexFunc(places, exists)
	if i < 0 {
		t.Fatal("OpenSSH's sftp-server is not installed (package openssh-sftp-server)")
	}
	return func(dir string, channel io.ReadWriter) {
		command := exec.Command(places[i], "-d", dir)
		command.Stdout = channel
		input, err := command.StdinPipe()
		if err != nil || command.Start() != nil {
			return
		}
		_, _ = io.Copy(input, channel)
		_ = input.Close()
		_ = command.Wait()
	}
}

// newOpenSSHFixture is a workspace next to an SSH server whose files OpenSSH's sftp-server serves, at the time at.
func newOpenSSHFixture(t *testing.T, minKeepDays int, at time.Time) (serverFixture, func(args ...string) []byte) {
	t.Helper()
	f := startServerFixture(t, sftptest.NewServing(t, sftptest.Behavior{Password: serverPassword}, serveOpenSSH(t)), minKeepDays)
	f.hub.Clock().Set(at)
	// The jump of the fixture clock to the real time ended the fixture's sessions.
	f.seed.Dev, f.seed.Adm = f.hub.Login("dev@test.local", apptest.Password), f.hub.Login(apptest.AdminEmail, apptest.Password)
	restic := fixtureRestic(t, f.storageFixture)
	return f, func(args ...string) []byte { return restic(f.storageFixture.server, f.token, args...) }
}

// resticOnServer runs restic over the repository's files on the server, without the hub.
func resticOnServer(t *testing.T, folder string) func(args ...string) []byte {
	t.Helper()
	return func(args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), resticBinary(t), append([]string{"--json", "--no-lock"}, args...)...)
		cmd.Env = []string{"RESTIC_REPOSITORY=" + folder, "RESTIC_PASSWORD=fixture-repository-password", "HOME=" + t.TempDir(), "TZ=UTC"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("restic %s on the server's files: %v: %s", args[0], err, out)
		}
		return out
	}
}

func readRestored(t *testing.T, target, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(target, strings.TrimPrefix(path, "/")))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestS19_A1_ResticThroughAnOpenSSHServer(t *testing.T) {
	now := time.Now()
	// Uploads are received two days back, past the one-day floor.
	f, run := newOpenSSHFixture(t, 1, now.Add(-48*time.Hour))
	f.move(t, f.onServer(nil))
	run("init")
	repo := fixtureRepo(t, f.storageFixture)
	dir := t.TempDir()
	big, small := filepath.Join(dir, "big.bin"), filepath.Join(dir, "small.sql")
	writeResticFixture(t, big, 20<<20)
	for _, content := range []string{"first", "second", "third"} {
		writeServerFile(t, small, content, time.Now())
		run("backup", "--host", "fixture", big, small)
	}
	snapshots := resticFixtureSnapshots(t, run)
	if len(snapshots) != 3 {
		t.Fatalf("snapshots = %d", len(snapshots))
	}
	at := f.hub.Clock().Now().UnixMilli()
	f.hub.Clock().Set(now)
	openWindow(t, f.storageFixture, f.m)
	run("forget", snapshots[0].ID, "--prune")
	if left := resticFixtureSnapshots(t, run); len(left) != 2 {
		t.Fatalf("snapshots after forget = %d", len(left))
	}
	if days, err := f.m.storage.ListTrash(t.Context(), repo); err != nil || len(days) != 1 || days[0].Files < 2 {
		t.Fatalf("trash after forget and prune = %+v, %v", days, err)
	}
	run("check", "--read-data")

	restic := fixtureRestic(t, f.storageFixture)
	user, password := repoReadCredentials(t, f.storageFixture, repo, nil)
	target := t.TempDir()
	restic(user, password, "--no-lock", "restore", "latest", "--target", target)
	if got := readRestored(t, target, small); got != "third" {
		t.Fatalf("the restored dump = %q", got)
	}
	user, password = repoReadCredentials(t, f.storageFixture, repo, &at)
	past := func(args ...string) []byte { return restic(user, password, append([]string{"--no-lock"}, args...)...) }
	if n := len(resticFixtureSnapshots(t, past)); n != 3 {
		t.Fatalf("point-in-time snapshots = %d", n)
	}
	target = t.TempDir()
	past("restore", snapshots[0].ID, "--target", target)
	if got := readRestored(t, target, small); got != "first" {
		t.Fatalf("the forgotten dump = %q", got)
	}
	direct := resticOnServer(t, f.file(repo))
	if n := len(resticFixtureSnapshots(t, direct)); n != 2 {
		t.Fatalf("snapshots without the hub = %d", n)
	}
	direct("check", "--read-data")
}

func TestS19_A2_WorkspaceMovesToAnOpenSSHServerAndBack(t *testing.T) {
	f, run := newOpenSSHFixture(t, 14, time.Now())
	run("init")
	small := filepath.Join(t.TempDir(), "small.sql")
	writeServerFile(t, small, "on the hub", time.Now())
	run("backup", "--host", "fixture", small)
	hubRepo := fixtureRepo(t, f.storageFixture)

	var proposed targetView
	f.propose(t, f.onServer(nil), 201, "").Decode(&proposed)
	f.approveAndApply(t, proposed.ID, false)
	writeServerFile(t, small, "on the server", time.Now())
	run("backup", "--host", "fixture", small)
	ownRepo := fixtureRepo(t, f.storageFixture)
	if n := len(resticFixtureSnapshots(t, resticOnServer(t, f.file(ownRepo)))); ownRepo == hubRepo || n != 1 {
		t.Fatalf("repository %s after %s holds %d snapshots", ownRepo, hubRepo, n)
	}

	restic := fixtureRestic(t, f.storageFixture)
	user, password := repoReadCredentials(t, f.storageFixture, hubRepo, nil)
	target := t.TempDir()
	restic(user, password, "--no-lock", "restore", "latest", "--target", target)
	if got := readRestored(t, target, small); got != "on the hub" {
		t.Fatalf("the frozen repository restores %q", got)
	}

	var back targetView
	f.propose(t, map[string]any{"kind": "hub"}, 201, "").Decode(&back)
	f.approveAndApply(t, back.ID, false)
	if repo := fixtureRepo(t, f.storageFixture); repo != hubRepo {
		t.Fatalf("the return to the hub made repository %s instead of reusing %s", repo, hubRepo)
	}
	if n := len(resticFixtureSnapshots(t, run)); n != 1 {
		t.Fatalf("snapshots after the return = %d", n)
	}
}
