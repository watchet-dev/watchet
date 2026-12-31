//go:build dbtest

package dbtest

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/test/backup/backupstest"
)

func runHostStyleDrill(t *testing.T, image, mysql string) {
	t.Helper()
	f := newDatabaseFixture(t)
	container := f.start(image, nil, "sleep", "infinity")
	debian := mysql == "mariadb"
	const (
		etc    = "/etc/watchet-agent"
		seed   = "CREATE TABLE example(id integer PRIMARY KEY, name varchar(80)); INSERT INTO example VALUES (1,'apple'),(2,'pear'),(3,'plum');"
		check  = "SELECT id,name FROM example ORDER BY id;"
		sqlite = "/var/tmp/watchet-fixture.sqlite"
	)
	pg := func(database, statement string) []byte {
		return f.docker([]byte(statement+"\n"), nil, "exec", "-i", container, "runuser", "-u", "postgres", "--",
			"psql", "-XAt", "-v", "ON_ERROR_STOP=1", "-d", database)
	}
	if debian {
		f.docker(nil, nil, "exec", container, "sh", "-ec", `
file=/etc/postgresql/17/main/pg_hba.conf
{ printf 'host all watchet_backup 127.0.0.1/32 scram-sha-256\nhost all watchet_backup ::1/128 scram-sha-256\nhost all watchet_backup 0.0.0.0/0 reject\nhost all watchet_backup ::/0 reject\n'; cat "$file"; } >"$file.next"
chown postgres:postgres "$file.next"
mv "$file.next" "$file"
pg_ctlcluster 17 main start
service mariadb start`)
		pg("postgres", "CREATE DATABASE fixture;")
		pg("fixture", seed+" ALTER TABLE example ENABLE ROW LEVEL SECURITY;")
		f.docker([]byte(seed), nil, "exec", "-i", container, "sqlite3", sqlite)
	} else {
		// systemd recreates the socket directory with RuntimeDirectoryMode=755; the image keeps 0700.
		f.docker(nil, nil, "exec", container, "sh", "-ec", "chmod 0755 /var/run/mysqld; service mysql start")
	}
	k := databaseKind{cli: mysql}
	k.seed(f, container)
	bridge := strings.TrimSpace(string(f.docker(nil, nil, "network", "inspect", "--format", "{{(index .IPAM.Config 0).Gateway}}", f.network)))
	h, admin, base, _ := setupHub(t, bridge)
	a := backupstest.NewAgent(t, h.Origin, backupstest.Enroll(t, h, admin, base, "Host fixture"))
	pw := filepath.Join(a.Etc, "secrets", "restic.pw")
	backupstest.Write(t, pw, "host-style-fixture-repository-password\n", 0o640)
	f.docker(nil, nil, "exec", container, "sh", "-ec", `
groupadd --system watchet-agent
useradd --system --gid watchet-agent --no-create-home --shell /usr/sbin/nologin watchet-agent
install -d -m 0750 -g watchet-agent /etc/watchet-agent /etc/watchet-agent/secrets
install -d -m 0700 /var/tmp/watchet-fixture-state /var/tmp/watchet-fixture-cache`)
	for src, dst := range map[string]string{
		a.Binary: "/usr/local/bin/watchet-agent", a.Restic: "/usr/local/bin/restic",
		pw: "/var/tmp/watchet-fixture.pw", filepath.Join(a.Etc, "agent.env"): etc + "/agent.env",
	} {
		f.docker(nil, nil, "cp", src, container+":"+dst)
	}
	if debian {
		f.docker([]byte("sources:\n  - name: sqlite-fixture\n    type: sqlite\n    path: "+sqlite+"\n"), nil,
			"exec", "-i", container, "sh", "-ec", "cat > /etc/watchet-agent/databases.yaml")
	}
	cmdEnv := []string{
		"env", "WATCHET_AGENT_RESTIC=/usr/local/bin/restic", "WATCHET_AGENT_CACHE=/var/tmp/watchet-fixture-cache",
		"WATCHET_AGENT_DATA_DIR=/var/tmp/watchet-fixture-state", "watchet-agent",
	}
	setup := append(append([]string{"exec", container}, cmdEnv...), "backup", "setup", "--yes", "--repo-password-file", "/var/tmp/watchet-fixture.pw")
	f.docker(nil, nil, setup...)
	f.docker(nil, nil, setup...)
	if got := strings.TrimSpace(string(f.docker(nil, nil, "exec", container, "stat", "-c", "%a", etc+"/secrets/restic.pw"))); got != "640" {
		t.Fatalf("host-style password mode: %s", got)
	}
	launch := []string{"exec", "-d", container, "sh", "-ec", "set -a; . /etc/watchet-agent/agent.env; set +a; exec \"$@\"", "agent"}
	f.docker(nil, nil, append(append(launch, cmdEnv...), "run")...)
	var jobs map[string]string
	want := 1
	if debian {
		want = 3
	}
	backupstest.Poll(t, 15*time.Second, "host-style sources did not report ready", func() bool {
		var page struct{ Items []backups.JobView }
		h.Do(admin, "GET", base+"/backups/jobs", nil).Want(t, 200, "").Decode(t, &page)
		jobs = make(map[string]string, want)
		for _, row := range page.Items {
			if row.Source.Present && row.Source.Error == "" {
				jobs[row.Source.Type] = row.ID
			}
		}
		if len(page.Items) > want {
			t.Fatalf("%d sources after the second setup, want %d", len(page.Items), want)
		}
		return len(jobs) == want
	})
	for kind, job := range jobs {
		raw, _ := runAndRestoreDump(t, h, admin, base, a, job)
		var before, after []byte
		switch kind {
		case "postgres":
			pg("postgres", "CREATE DATABASE restored;")
			f.docker(raw, nil, "exec", "-i", container, "runuser", "-u", "postgres", "--",
				"pg_restore", "--exit-on-error", "--no-owner", "-d", "restored")
			before, after = pg("fixture", check), pg("restored", check)
		case "mysql":
			k.sql(f, container, "mysql", "CREATE DATABASE restored;")
			f.docker(raw, nil, "exec", "-i", container, mysql, "-uroot", "restored")
			before, after = k.sql(f, container, "fixture", check), k.sql(f, container, "restored", check)
		case "sqlite":
			restored := "/var/tmp/watchet-restored.sqlite"
			f.docker(raw, nil, "exec", "-i", container, "sh", "-ec", "cat > /var/tmp/watchet-restored.sqlite")
			before = f.docker(nil, nil, "exec", container, "sqlite3", sqlite, check)
			after = f.docker(nil, nil, "exec", container, "sqlite3", restored, check)
		default:
			t.Fatalf("unexpected source kind %q", kind)
		}
		if !bytes.Equal(before, after) || !bytes.Contains(after, []byte("plum")) {
			t.Fatalf("%s host-style restore differs", kind)
		}
	}
}
