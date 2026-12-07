//go:build itest && stage5acceptance

package acceptance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/test/backup/backupstest"
	"github.com/watchet-dev/watchet/test/hubtest"
)

const (
	backupPasswordCanary = "fixture-repository-cobalt-candle-34"
	backupDataCanary     = "fixture-database-dandelion-92"
)

type backupAcceptance struct {
	alertHub
	agent  backupstest.Agent
	store  backupstest.Client
	source string
	job    string
}

func newBackupAcceptance(t *testing.T) backupAcceptance {
	t.Helper()
	h := alertingHub(t, "WATCHET_BACKUP_MIN_FREE_GB=1")
	return addBackupAgent(t, h, false)
}

func addBackupAgent(t *testing.T, h alertHub, setup bool) backupAcceptance {
	t.Helper()
	a := backupstest.NewAgent(t, h.h.Origin, backupstest.Enroll(t, h.h, h.admin, h.base, "Backup agent"))
	source := filepath.Join(a.Dir, "fixture.sqlite")
	backupstest.Write(t, filepath.Join(a.Etc, "databases.yaml"), "sources:\n  - name: fixture\n    type: sqlite\n    path: "+source+"\n", 0o640)
	// Drive the unavailable and repaired source through the real agent without a host SQLite CLI dependency.
	backupstest.Write(t, filepath.Join(a.Dir, "sqlite3"), `#!/bin/sh
set -eu
case "$1" in
  --version) echo 'SQLite fixture';;
  -bail)
    if [ ! -f "$2" ]; then echo 'fixture database is unavailable' >&2; exit 1; fi
    filename=${3#'.backup '}
    filename=${filename#\"}
    filename=${filename%\"}
    cp "$2" "$filename";;
  *) echo ok;;
esac
`, 0o700)
	a.Env = append(a.Env, "PATH="+a.Dir+":"+os.Getenv("PATH"))
	store := backupstest.Client{HTTP: h.h.Client(), URL: h.h.Origin + "/api/watchet/restic/" + a.Enrolled.ServerID + "/", Username: a.Enrolled.ServerID, Password: a.Enrolled.Token}
	f := backupAcceptance{alertHub: h, agent: a, store: store, source: source}
	if setup {
		for _, socket := range []string{"/var/run/postgresql/.s.PGSQL.5432", "/var/run/mysqld/mysqld.sock"} {
			if _, err := os.Lstat(socket); !os.IsNotExist(err) {
				t.Fatal("the isolated SQLite setup test requires an empty default database socket path")
			}
		}
		a.Env = append(a.Env, "WATCHET_TEST_DOCKER_SOCKET="+filepath.Join(a.Dir, "absent-docker.sock"))
		f.seed(t)
		supplied := filepath.Join(a.Dir, "supplied.pw")
		backupstest.Write(t, supplied, backupPasswordCanary+"\n", 0o600)
		// The fixture is the only Laravel project exposed to this agenttest setup command.
		backupstest.Write(t, filepath.Join(a.Dir, ".env"), "DB_CONNECTION=sqlite\nDB_DATABASE="+source+"\n", 0o600)
		cmd := a.Command(t.Context(), "backup", "setup", "--yes", "--laravel", a.Dir, "--repo-password-file", supplied)
		var output bytes.Buffer
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stop := watchBackupArgv(t, cmd.Process.Pid, a.Enrolled.Token)
		err := cmd.Wait()
		stop()
		refuseCanaries(t, "agent setup output", output.Bytes(), []byte(backupPasswordCanary), []byte(a.Enrolled.Token))
		if err != nil {
			t.Fatalf("SQLite backup setup: %v", err)
		}
		if err := os.Remove(supplied); err != nil {
			t.Fatal(err)
		}
	} else {
		backupstest.Write(t, filepath.Join(a.Etc, "secrets", "restic.pw"), backupPasswordCanary+"\n", 0o640)
		backupstest.Restic(t, a, "rest:"+store.URL, store.Username, store.Password, "init")
	}
	pid, _ := a.StartProcess(t)
	if setup {
		t.Cleanup(watchBackupArgv(t, pid, a.Enrolled.Token))
	}
	backupstest.Poll(t, 10*time.Second, "agent did not report its backup source", func() bool {
		var page struct{ Items []backups.JobView }
		h.h.Do(h.admin, "GET", h.base+"/backups/jobs", nil).Want(t, 200, "").Decode(t, &page)
		if len(page.Items) != 1 {
			return false
		}
		f.job = page.Items[0].ID
		return true
	})
	return f
}

func (f backupAcceptance) seed(t *testing.T) {
	t.Helper()
	d, err := sql.Open("sqlite", f.source)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.ExecContext(t.Context(), "CREATE TABLE fixture (value TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(t.Context(), "INSERT INTO fixture VALUES (?)", backupDataCanary); err != nil {
		t.Fatal(err)
	}
}

func (f backupAcceptance) run(t *testing.T, status string) backups.Run {
	t.Helper()
	id := f.startRun(t)
	return f.awaitRun(t, id, status)
}

func (f backupAcceptance) startRun(t *testing.T) string {
	t.Helper()
	job := f.base + "/backups/jobs/" + f.job
	var request struct {
		RunID string `json:"run_id"`
	}
	f.h.Do(f.admin, "POST", job+"/run", map[string]string{}).Want(t, 202, "").Decode(t, &request)
	return request.RunID
}

func (f backupAcceptance) awaitRun(t *testing.T, id, status string) backups.Run {
	t.Helper()
	job := f.base + "/backups/jobs/" + f.job
	var result backups.Run
	backupstest.Poll(t, 5*time.Minute, "backup run did not finish", func() bool {
		var rows struct{ Items []backups.Run }
		f.h.Do(f.admin, "GET", job+"/runs", nil).Want(t, 200, "").Decode(t, &rows)
		for _, run := range rows.Items {
			if run.ID == id && run.Status != "queued" && run.Status != "running" {
				result = run
				return true
			}
		}
		return false
	})
	if result.Status != status {
		t.Fatalf("backup %s: expected %s, got %s (%s)", result.ID, status, result.Status, result.Error)
	}
	return result
}

func (f backupAcceptance) repo(t *testing.T) backups.RepoView {
	t.Helper()
	var rows struct{ Items []backups.RepoView }
	f.h.Do(f.admin, "GET", f.base+"/backups/repos", nil).Want(t, 200, "").Decode(t, &rows)
	if len(rows.Items) != 1 {
		t.Fatalf("expected one repository, got %d", len(rows.Items))
	}
	return rows.Items[0]
}

func (f backupAcceptance) readToken(t *testing.T, repo string, asOf *int64) backups.SessionReadToken {
	t.Helper()
	body := map[string]int64{}
	if asOf != nil {
		body["as_of_ms"] = *asOf
	}
	confirm := f.h.Confirm(f.admin, hubtest.Password, "backup.read_access", repo)
	var token backups.SessionReadToken
	f.h.Do(f.admin, "POST", f.base+"/backups/repos/"+repo+"/read-token", body, "X-Watchet-Confirm", confirm).
		Want(t, 201, "").Decode(t, &token)
	return token
}

func TestS5_A2_BackupFailureAndRecovery(t *testing.T) {
	f := newBackupAcceptance(t)
	result := f.run(t, "failed")
	if !strings.Contains(result.LogTail, "fixture database is unavailable") {
		t.Fatal("dump failure omitted stderr")
	}
	f.bot.await(t, 10*time.Second)
	f.seed(t)
	f.run(t, "success")
	backupstest.Poll(t, 10*time.Second, "backup did not send its recovery notification", func() bool {
		texts, _ := f.bot.snapshot()
		return len(texts) >= 2
	})
	texts, _ := f.bot.snapshot()
	if len(texts) != 2 || !strings.Contains(strings.ToLower(texts[1]), "recover") {
		t.Fatal("expected a single failure and recovery")
	}
}

func TestS5_A4_S5_PWD_5_S5_3_S5_5_LocalRepositoryRecovery(t *testing.T) {
	f := addBackupAgent(t, alertingHub(t, "WATCHET_BACKUP_MIN_FREE_GB=1"), true)
	f.run(t, "success")
	f.h.Do(f.admin, "POST", f.base+"/backups/repos/"+f.repo(t).ID+"/maintain", map[string]string{}).Want(t, 202, "")
	backupstest.Poll(t, 30*time.Second, "backup maintenance did not complete", func() bool {
		repo := f.repo(t)
		if repo.LastMaintenanceOK == nil {
			return false
		}
		if !*repo.LastMaintenanceOK || repo.LastCheckOK == nil || !*repo.LastCheckOK {
			t.Fatal("backup maintenance or its repository check failed")
		}
		return true
	})
	f.h.Stop()
	assertBackupCanariesAbsent(t, f)
	copyDir := t.TempDir()
	if err := os.CopyFS(copyDir, os.DirFS(filepath.Join(f.h.Dir, "restic", f.agent.Enrolled.ServerID))); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"watchet.db", "encryption.key"} {
		if err := os.Rename(filepath.Join(f.h.Dir, name), filepath.Join(t.TempDir(), name)); err != nil {
			t.Fatal(err)
		}
	}
	recovered := backupstest.Restic(t, f.agent, copyDir, "", "", "--no-lock", "dump", "latest", "/fixture.sqlite")
	if !bytes.Equal(recovered, mustRead(t, f.source)) {
		t.Fatal("locally recovered database differs")
	}
}

func watchBackupArgv(t *testing.T, pid int, token string) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan bool, 1)
	go func() {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				result <- false
				return
			case <-ticker.C:
				if backupArgvContains(strconv.Itoa(pid), token) {
					result <- true
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		if <-result {
			t.Error("fixture credential appeared in one of the agent command lines")
		}
	}
}

func backupArgvContains(pid, token string) bool {
	path := filepath.Join("/proc", pid)
	argv, err := os.ReadFile(filepath.Join(path, "cmdline"))
	if err != nil {
		return false
	}
	if bytes.Contains(argv, []byte(backupPasswordCanary)) || bytes.Contains(argv, []byte(token)) {
		return true
	}
	threads, _ := filepath.Glob(filepath.Join(path, "task", "*", "children"))
	for _, thread := range threads {
		children, _ := os.ReadFile(thread)
		for _, id := range strings.Fields(string(children)) {
			if backupArgvContains(id, token) {
				return true
			}
		}
	}
	return false
}

func assertBackupCanariesAbsent(t *testing.T, f backupAcceptance) {
	t.Helper()
	canaries := [][]byte{[]byte(backupPasswordCanary), []byte(backupDataCanary), []byte(f.agent.Enrolled.Token)}
	scan := func(root string) {
		t.Helper()
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type().IsRegular() && entry.Name() != "encryption.key" {
				refuseCanaries(t, filepath.Base(path), mustRead(t, path), canaries...)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	scan(f.h.Dir)
	scan(f.agent.State)
	refuseCanaries(t, "agent log", mustRead(t, f.agent.Log), canaries...)
	refuseCanaries(t, "hub log", []byte(f.h.Logs()), canaries...)
}

func TestS5_A7_PointInTimeReadAfterUntrustedWrites(t *testing.T) {
	f := newBackupAcceptance(t)
	f.seed(t)
	f.run(t, "success")
	taken := time.Now().UnixMilli()
	root := filepath.Join(f.h.Dir, "restic", f.agent.Enrolled.ServerID)
	before := repositoryDigests(t, root)
	backupstest.Poll(t, time.Second, "clock did not pass original receipt timestamp", func() bool { return time.Now().UnixMilli() > taken })
	for path := range before {
		f.store.Want(t, 403, "DELETE", path, nil)
		want := 400
		if path == "config" {
			want = 403
		}
		f.store.Want(t, want, "POST", path, strings.NewReader("different bytes"))
	}
	for _, kind := range []string{"keys", "index", "locks"} {
		raw := "untrusted fixture " + kind
		path := kind + "/" + fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
		f.store.Want(t, 200, "POST", path, strings.NewReader(raw))
		if kind == "locks" {
			f.store.Want(t, 200, "DELETE", path, nil)
		}
	}
	after := repositoryDigests(t, root)
	for file, digest := range before {
		if after[file] != digest {
			t.Fatalf("existing file changed: %s", file)
		}
	}
	f.bot.await(t, 10*time.Second)
	token := f.readToken(t, f.repo(t).ID, &taken)
	read := backupstest.Client{HTTP: f.h.Client(), URL: token.RepoURL, Username: token.Username, Password: token.Token}
	restored := backupstest.Restic(t, f.agent, "rest:"+read.URL, read.Username, read.Password, "--no-lock", "dump", "latest", "/fixture.sqlite")
	if !bytes.Equal(restored, mustRead(t, f.source)) {
		t.Fatal("point-in-time restore changed after rejected deletion and additional files")
	}
	backupstest.Restic(t, f.agent, "rest:"+read.URL, read.Username, read.Password, "--no-lock", "check")
}

func repositoryDigests(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	result := make(map[string][32]byte)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(rel, "data/") {
			rel = "data/" + filepath.Base(rel)
		}
		if !strings.HasPrefix(rel, "locks/") {
			result[rel] = sha256.Sum256(mustRead(t, path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestS5_A6_S5_6_WorkspaceBudgetIsolation(t *testing.T) {
	f := newBackupAcceptance(t)
	other := createWorkspace(f.h, f.admin, "backup-isolation")
	base := api + "/w/" + other.Slug
	f.h.Do(f.admin, "POST", base+"/members/self", map[string]string{"role": "developer"},
		"X-Watchet-Confirm", f.h.Confirm(f.admin, hubtest.Password, "member.self", other.ID)).Want(t, 200, "")
	otherHub := f.alertHub
	otherHub.base = base
	peer := addBackupAgent(t, otherHub, false)
	var spaces struct{ Items []workspace }
	f.h.Do(f.admin, "GET", api+"/workspaces", nil).Want(t, 200, "").Decode(t, &spaces)
	var workspaceID string
	for _, w := range spaces.Items {
		if f.base == api+"/w/"+w.Slug {
			workspaceID = w.ID
		}
	}
	confirm := f.h.Confirm(f.admin, hubtest.Password, "workspace.limits", workspaceID)
	f.h.Do(f.admin, "PATCH", api+"/workspaces/"+workspaceID+"/limits", map[string]any{"limits": map[string]int{"backup_gb": 1}},
		"X-Watchet-Confirm", confirm).Want(t, 200, "")
	backupstest.FillSQLite(t, f.source, 1040)
	backupstest.FillSQLite(t, peer.source, 32)
	client := f.h.Client()
	f.h.Do(client, "GET", api+"/health", nil).Want(t, 200, "")
	stop := make(chan struct{})
	health := make(chan error, 1)
	go func() { health <- monitorBackupHealth(t.Context(), f.h, client, 100*time.Millisecond, stop) }()
	finish := sync.OnceFunc(func() {
		close(stop)
		if err := <-health; err != nil {
			t.Error(err)
		}
	})
	defer finish()
	first, second := f.startRun(t), peer.startRun(t)
	peer.awaitRun(t, second, "success")
	failed := f.awaitRun(t, first, "failed")
	finish()
	f.h.Do(client, "GET", api+"/health", nil).Want(t, 200, "")
	if !strings.Contains(failed.Error, "workspace storage limit reached") {
		t.Fatalf("expected workspace storage refusal, got %q", failed.Error)
	}
	f.bot.await(t, 10*time.Second)
	texts, _ := f.bot.snapshot()
	if len(texts) != 1 || !strings.Contains(texts[0], "workspace storage limit reached") {
		t.Fatalf("expected one quota failure notification, got %d messages", len(texts))
	}
}

func monitorBackupHealth(ctx context.Context, h *hubtest.Hub, client *http.Client, period time.Duration, stop <-chan struct{}) error {
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		res, err := h.Request(ctx, client, http.MethodGet, api+"/health", nil)
		if err != nil {
			return fmt.Errorf("probe backup health: %w", err)
		}
		if res.Status != http.StatusOK {
			return fmt.Errorf("backup health returned HTTP %d", res.Status)
		}
		select {
		case <-stop:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func TestS5_A6_HealthProbeReportsFailureBetweenRunPolls(t *testing.T) {
	probes := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != api+"/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		select {
		case probes <- struct{}{}:
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := monitorBackupHealth(ctx, &hubtest.Hub{Origin: srv.URL}, srv.Client(), time.Millisecond, nil); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("health probe error = %v, want HTTP 503", err)
	}
}
