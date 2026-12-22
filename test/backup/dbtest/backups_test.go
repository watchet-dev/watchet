//go:build dbtest

package dbtest

import (
	"bytes"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/redact"
	"github.com/watchet-dev/watchet/test/backup/backupstest"
	"github.com/watchet-dev/watchet/test/hubtest"
)

const dbFixturePassword = "disposable-db-fixture-password-7"

const postgresDataCanary = "fixture-postgres-restore-lantern-5738"

type databaseKind struct {
	image, cli string
	env        []string
	ready      []string
}

var dockerDatabases = []databaseKind{
	{"postgres:16", "psql", []string{"POSTGRES_PASSWORD=" + dbFixturePassword}, []string{"pg_isready", "-h", "127.0.0.1", "-U", "postgres"}},
	{"mysql:8.4", "mysql", []string{"MYSQL_ROOT_PASSWORD=" + dbFixturePassword}, []string{"mysqladmin", "-h", "127.0.0.1", "ping", "--silent"}},
	{"mariadb:11.4", "mariadb", []string{"MARIADB_ROOT_PASSWORD=" + dbFixturePassword}, []string{"mariadb-admin", "-h", "127.0.0.1", "ping", "--silent"}},
}

func (k databaseKind) postgres() bool { return k.cli == "psql" }

func (k databaseKind) sql(f databaseFixture, name, database, statement string) []byte {
	f.t.Helper()
	if k.postgres() {
		return f.docker([]byte(statement+"\n"), nil, "exec", "-i", name, "psql", "-v", "ON_ERROR_STOP=1", "-At", "-U", "postgres", "-d", database)
	}
	return f.docker([]byte(statement+"\n"), nil, "exec", "-i", name, "sh", "-ec",
		`export MYSQL_PWD="${MYSQL_ROOT_PASSWORD:-$MARIADB_ROOT_PASSWORD}"; exec "$0" -uroot -N "$@"`, k.cli, database)
}

func (k databaseKind) seed(f databaseFixture, name string) {
	f.t.Helper()
	systemDatabase := "mysql"
	if k.postgres() {
		systemDatabase = "postgres"
	}
	k.sql(f, name, systemDatabase, "CREATE DATABASE fixture;")
	k.sql(f, name, "fixture", "CREATE TABLE example(id integer PRIMARY KEY, name varchar(80)); INSERT INTO example VALUES (1,'apple'),(2,'pear'),(3,'plum');")
	if k.postgres() {
		k.sql(f, name, "fixture", "INSERT INTO example VALUES (4,'"+postgresDataCanary+"');")
		k.sql(f, name, "fixture", "ALTER TABLE example ENABLE ROW LEVEL SECURITY;")
		f.docker(nil, nil, "exec", name, "sh", "-ec", `
			file="$PGDATA/pg_hba.conf"
			{ printf 'host all watchet_backup 0.0.0.0/0 reject\nhost all watchet_backup ::/0 reject\n'; cat "$file"; } >"$file.next"
			chown postgres:postgres "$file.next"
			mv "$file.next" "$file"
			psql -U postgres -Atc 'SELECT pg_reload_conf()'`)
		backupstest.Poll(f.t, 5*time.Second, "fixture PostgreSQL HBA rules did not reload", func() bool {
			data, err := f.command(nil, nil, "exec", name, "psql", "-U", "postgres", "-Atc",
				"SELECT count(*) FROM pg_hba_file_rules WHERE auth_method='reject' AND 'watchet_backup'=ANY(user_name)")
			return err == nil && strings.TrimSpace(string(data)) == "2"
		})
	}
}

func setupHub(t *testing.T, bridge ...string) (*hubtest.Hub, *http.Client, string, *atomic.Int64) {
	t.Helper()
	var readAlerts atomic.Int64
	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var body bytes.Buffer
			_, _ = body.ReadFrom(r.Body)
			if strings.Contains(strings.ToLower(body.String()), "can read the backups") {
				readAlerts.Add(1)
			}
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1,"first_name":"fixture"}}`))
	}))
	t.Cleanup(bot.Close)
	h := hubtest.New(t, backupstest.Artifact(t, "watchet-alerttest"))
	if len(bridge) != 0 {
		listener, err := net.Listen("tcp4", net.JoinHostPort(bridge[0], "0"))
		if err != nil {
			t.Fatal(err)
		}
		h.Address = listener.Addr().String()
		h.Origin = "http://" + h.Address
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
	}
	h.Env = append(h.Env, "WATCHET_BACKUP_MIN_FREE_GB=1", "WATCHET_TELEGRAM_API_URL="+bot.URL)
	h.StartReady(10 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	h.Do(admin, "PATCH", hubtest.API+"/settings", map[string]string{"netcheck_targets": ""},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "settings.netcheck", "global")).Want(t, 200, "")
	var w struct{ ID string }
	h.Do(admin, "POST", hubtest.API+"/workspaces", map[string]string{"name": "Backup", "slug": "backups"}).Want(t, 201, "").Decode(t, &w)
	// A new workspace may not keep dumps in hub storage until a hub admin allows it (S14-HST-1).
	h.Do(admin, "PATCH", hubtest.API+"/workspaces/"+w.ID+"/limits", map[string]bool{"allow_hub_storage": true},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "workspace.limits", w.ID)).Want(t, 200, "")
	base := hubtest.API + "/w/backups"
	h.Do(admin, "POST", base+"/channels", map[string]any{"name": "Fixture", "type": "telegram", "config": map[string]any{
		"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZacceptance", "chat_id": -1001,
	}}).Want(t, 201, "")
	return h, admin, base, &readAlerts
}

func runBackupDrill(t *testing.T, k databaseKind, secondServer bool) {
	t.Helper()
	f := newDatabaseFixture(t)
	container := f.start(k.image, k.env)
	f.ready(container, k.ready...)
	k.seed(f, container)
	socket := f.dockerSocket(container)
	h, admin, base, readAlerts := setupHub(t)
	a := backupstest.NewAgent(t, h.Origin, backupstest.Enroll(t, h, admin, base, "Database fixture"))
	a.Env = append(a.Env, "WATCHET_TEST_DOCKER_SOCKET="+socket)
	// The production restic environment excludes fixture settings. Propagate the socket through the test wrapper.
	wrapper := filepath.Join(a.Dir, "restic")
	backupstest.Write(t, wrapper, "#!/bin/sh\nexport WATCHET_TEST_DOCKER_SOCKET="+strconv.Quote(socket)+
		"\nexec "+strconv.Quote(a.Restic)+" \"$@\"\n", 0o700)
	a.Env = append(a.Env, "WATCHET_AGENT_RESTIC="+wrapper)
	setup := func() string {
		cmd := a.Command(f.ctx, "backup", "setup", "--yes")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("database setup failed: %v", err)
		}
		return string(output)
	}
	if output := setup(); strings.Count(output, "This password is the only key to your backups") != 1 {
		t.Fatal("setup did not print a new repository password once")
	}
	pw := filepath.Join(a.Etc, "secrets", "restic.pw")
	if info, err := os.Stat(pw); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatal("setup did not protect the repository password file")
	}
	if output := setup(); strings.Contains(output, "This password is the only key to your backups") {
		t.Fatal("repeated setup printed the password")
	}
	stopAgent := a.Start(t)
	job := awaitDatabaseJob(t, h, admin, base)
	raw, filename := runAndRestoreDump(t, h, admin, base, a, job)
	restore := container
	if secondServer {
		restore = f.start(k.image, k.env)
		f.ready(restore, k.ready...)
	}
	systemDatabase := "mysql"
	if k.postgres() {
		systemDatabase = "postgres"
	}
	k.sql(f, restore, systemDatabase, "CREATE DATABASE restored;")
	if k.postgres() {
		f.docker(raw, nil, "exec", "-i", restore, "pg_restore", "--no-owner", "--exit-on-error", "-U", "postgres", "-d", "restored")
	} else {
		f.docker(raw, nil, "exec", "-i", restore, "sh", "-ec",
			`export MYSQL_PWD="${MYSQL_ROOT_PASSWORD:-$MARIADB_ROOT_PASSWORD}"; exec "$0" -uroot restored`, k.cli)
	}
	query := "SELECT id,name FROM example ORDER BY id;"
	if before, after := k.sql(f, container, "fixture", query), k.sql(f, restore, "restored", query); !bytes.Equal(before, after) || !bytes.Contains(after, []byte("plum")) {
		t.Fatal("restored rows differ")
	} else if k.postgres() && !bytes.Contains(after, []byte(postgresDataCanary)) {
		t.Fatal("restored PostgreSQL rows are missing the canary")
	}
	backupstest.Poll(t, 10*time.Second, "no read access notification", func() bool { return readAlerts.Load() == 1 })
	if k.postgres() {
		stopAgent()
		h.Stop()
		assertOfflinePostgresRestore(t, h, a, raw, filename)
	}
}

func assertOfflinePostgresRestore(t *testing.T, h *hubtest.Hub, a backupstest.Agent, raw []byte, filename string) {
	t.Helper()
	moved := t.TempDir()
	for _, name := range []string{"watchet.db", "encryption.key"} {
		if err := os.Rename(filepath.Join(h.Dir, name), filepath.Join(moved, name)); err != nil {
			t.Fatal(err)
		}
	}
	assertCanaryAbsent := func(path string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(postgresDataCanary)) {
			t.Fatalf("PostgreSQL canary found in hub file %s", filepath.Base(path))
		}
	}
	assertCanaryAbsent(filepath.Join(moved, "watchet.db"))
	if err := filepath.WalkDir(h.Dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			assertCanaryAbsent(path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	copyDir := t.TempDir()
	if err := os.CopyFS(copyDir, os.DirFS(filepath.Join(h.Dir, "restic", a.Enrolled.ServerID))); err != nil {
		t.Fatal(err)
	}
	recovered := backupstest.Restic(t, a, copyDir, "", "", "--no-lock", "dump", "latest", "/"+filename)
	if !bytes.Equal(recovered, raw) {
		t.Fatal("offline PostgreSQL dump differs from the read-token dump")
	}
}

func runAndRestoreDump(t *testing.T, h *hubtest.Hub, admin *http.Client, base string, a backupstest.Agent, job string) ([]byte, string) {
	t.Helper()
	h.Do(admin, "PATCH", base+"/backups/jobs/"+job, map[string]bool{"enabled": true}).Want(t, 200, "")
	var command struct {
		RunID string `json:"run_id"`
	}
	h.Do(admin, "POST", base+"/backups/jobs/"+job+"/run", map[string]any{}).Want(t, 202, "").Decode(t, &command)
	backupstest.Poll(t, 45*time.Second, "database fixture backup did not finish", func() bool {
		var list struct{ Items []backups.Run }
		h.Do(admin, "GET", base+"/backups/jobs/"+job+"/runs", nil).Want(t, 200, "").Decode(t, &list)
		if len(list.Items) == 0 || list.Items[0].Status == "queued" || list.Items[0].Status == "running" {
			return false
		}
		if len(list.Items) != 1 || list.Items[0].ID != command.RunID || list.Items[0].Status != "success" {
			t.Fatalf("database fixture backup failed: %s", redact.String(list.Items[0].Error+" "+list.Items[0].LogTail))
		}
		return true
	})
	var snapshots struct{ Items []backups.Snapshot }
	h.Do(admin, "GET", base+"/backups/jobs/"+job+"/snapshots", nil).Want(t, 200, "").Decode(t, &snapshots)
	if len(snapshots.Items) != 1 || !snapshots.Items[0].Present {
		t.Fatal("fixture snapshot was not recorded")
	}
	snapshot := snapshots.Items[0]
	var token backups.SessionReadToken
	h.Do(admin, "POST", base+"/backups/repos/"+snapshot.RepoID+"/read-token", map[string]any{},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "backup.read_access", snapshot.RepoID)).
		Want(t, 201, "").Decode(t, &token)
	return backupstest.Restic(t, a, "rest:"+token.RepoURL, token.Username, token.Token,
		"--no-lock", "dump", snapshot.ShortID, "/"+snapshot.FileName), snapshot.FileName
}

func awaitDatabaseJob(t *testing.T, h *hubtest.Hub, admin *http.Client, base string) string {
	t.Helper()
	var id string
	backupstest.Poll(t, 10*time.Second, "no database job was reported", func() bool {
		var rows struct{ Items []backups.JobView }
		h.Do(admin, "GET", base+"/backups/jobs", nil).Want(t, 200, "").Decode(t, &rows)
		if len(rows.Items) != 1 {
			return false
		}
		id = rows.Items[0].ID
		return rows.Items[0].Source.Present && rows.Items[0].Source.Error == ""
	})
	return id
}

func TestS5_A1_S5_A4_DockerPostgreSQLRestore(t *testing.T) {
	runBackupDrill(t, dockerDatabases[0], true)
}

func TestS5_A8_S5_A9_DockerDatabaseDrills(t *testing.T) {
	for _, kind := range dockerDatabases[1:] {
		t.Run(kind.image, func(t *testing.T) { runBackupDrill(t, kind, false) })
	}
}

func TestS5_A8_S5_A9_HostStyleImages(t *testing.T) {
	for _, host := range []struct {
		image string
		cli   string
	}{
		{"watchet-it-hostdb-debian:stage5", "mariadb"},
		{"watchet-it-hostdb-ubuntu:stage5", "mysql"},
	} {
		t.Run(host.image, func(t *testing.T) {
			if _, err := exec.CommandContext(t.Context(), "docker", "image", "inspect", "--format", "{{.Id}}", host.image).Output(); err != nil {
				t.Fatal("host-style image is missing: run make itest-images RACE=0")
			}
			runHostStyleDrill(t, host.image, host.cli)
		})
	}
}
