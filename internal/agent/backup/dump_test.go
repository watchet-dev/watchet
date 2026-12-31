package backup

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestS5_DMP_1_S5_DMP_5_S5_DMP_7_DumpPlans(t *testing.T) {
	dir := t.TempDir()
	passwordFile := filepath.Join(dir, "fixture.pw")
	const password = `fixture:'\secret`
	if err := os.WriteFile(passwordFile, []byte(password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name    string
		source  Source
		wantArg string
		wantEnv string
	}{
		{"postgres host", Source{Type: "postgres", Host: "::1", Port: 5432, User: "backup", Database: `a'\b`}, `-h ::1 -p 5432 -U backup -d dbname='a\'\\b'`, "PGPASSFILE="},
		{"postgres socket", Source{Type: "postgres", Socket: "/run/db", Port: 5432, User: "backup", Database: "db"}, "-h /run/db -p 5432", "PGPASSFILE="},
		{"postgres docker", Source{Type: "postgres", Docker: "db", User: "backup", Database: "db"}, "docker-exec --env PGPASSWORD db -- pg_dump", "PGPASSWORD=" + password},
		{"mysql host", Source{Type: "mysql", Tool: "mysqldump", Host: "127.0.0.1", Port: 3306, User: "backup", Database: "db"}, "--single-transaction --quick --no-tablespaces --routines --triggers --events db", ""},
		{"mysql docker", Source{Type: "mysql", Tool: "mariadb-dump", Docker: "db", User: "backup", Database: "app"}, "docker-exec --env MYSQL_PWD db -- mariadb-dump --user=backup", "MYSQL_PWD=" + password},
		{"sqlite", Source{Type: "sqlite", Path: "/db/app.db"}, "sqlite3 -bail /db/app.db", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.source.Type != "sqlite" {
				tt.source.PasswordFile = passwordFile
			}
			plan, err := PrepareDump(tt.source, "/usr/bin/watchet-agent", dir)
			if err != nil {
				t.Fatal(err)
			}
			defer plan.Cleanup()
			argv := strings.Join(plan.Argv, " ")
			if !strings.Contains(argv, tt.wantArg) || strings.Contains(argv, password) || strings.Contains(argv, "--databases") || !strings.HasPrefix(strings.Join(plan.Env, " "), tt.wantEnv) {
				t.Fatal("incorrect arguments or secret placement")
			}
			if plan.Temp != "" {
				info, err := os.Stat(plan.Temp)
				if err != nil || info.Mode().Perm() != 0o600 {
					t.Fatalf("temp file: %v %v", info, err)
				}
				plan.Cleanup()
				if _, err = os.Stat(plan.Temp); !os.IsNotExist(err) {
					t.Fatalf("temp file remains: %v", err)
				}
			}
		})
	}
	if err := os.WriteFile(filepath.Join(dir, "dump-abandoned"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CleanTemp(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "dump-abandoned")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestS5_DMP_2_S5_DMP_7_DumpCheckFramesAndExitCodes(t *testing.T) {
	for _, tt := range []struct {
		typ, script, message string
		exit                 int
	}{
		{"postgres", "printf PGDMP; printf warning >&2", "warning", 0},
		{"sqlite", `printf 'SQLite format 3\000payload'`, "", 0},
		{"mysql", "printf 'sql\\n-- Dump completed on Sunday\\n\\n'", "", 0},
		{"postgres", "printf invalid", "framing check failed: missing head", 3},
		{"mysql", "printf 'some sql'", "framing check failed: missing trailer", 3},
		{"postgres", "printf PGDMP; exit 47", "dump tool exited with code 47", 2},
	} {
		var out, stderr bytes.Buffer
		code := DumpCheck(t.Context(), []string{"--type", tt.typ, "--", "sh", "-c", tt.script}, os.Getenv("PATH"), &out, &stderr)
		if code != tt.exit || !strings.Contains(stderr.String(), tt.message) || out.Len() == 0 {
			t.Errorf("%s code %d out %q stderr %q", tt.typ, code, out.String(), stderr.String())
		}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	var stderr bytes.Buffer
	code := DumpCheck(t.Context(), []string{"--type", "postgres", "--", "sh", "-c", "printf PGDMP; head -c 1073741819 /dev/zero"}, os.Getenv("PATH"), io.Discard, &stderr)
	runtime.ReadMemStats(&after)
	if code != 0 || !raceEnabled && after.TotalAlloc-before.TotalAlloc >= 2<<20 {
		t.Fatalf("1 GiB stream: exit %d allocations %d stderr %s", code, after.TotalAlloc-before.TotalAlloc, stderr.String())
	}
}

func TestS5_DMP_1_S5_CONF_4_SQLiteToolAndIntegrityCheck(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "sqlite3")
	const script = `#!/bin/sh
case "$1" in
  --version) printf 'sqlite fixture\nextra line\n' ;;
  -bail) case "$3 $4" in '.timeout 30000 .backup '*) exit 0 ;; *) exit 21 ;; esac ;;
  *) [ "$2" = 'PRAGMA integrity_check' ] && printf '%s\n' "$CHECK_RESULT" ;;
esac
`
	if err := os.WriteFile(tool, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	source := Source{Type: "sqlite", Path: filepath.Join(dir, "app.db")}
	if err := os.WriteFile(source.Path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	version, err := ToolProbe(nil, dir)(t.Context(), source, "sqlite3")
	if err != nil || version != "sqlite fixture" {
		t.Fatalf("version %q: %v", version, err)
	}
	plan, err := PrepareDump(source, "/usr/bin/watchet-agent", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Cleanup()
	if err := plan.PrepareSQLite(t.Context(), dir, []string{"CHECK_RESULT=ok"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := plan.PrepareSQLite(t.Context(), dir, []string{"CHECK_RESULT=corrupt"}, io.Discard); err == nil {
		t.Fatal("accepted a corrupt SQLite dump")
	}
}

// libpq matches a connection through its default socket directory against the
// pgpass host "localhost", and any other directory against its path.
func TestS5_DMP_1_PostgresSocketPasswordFileMatchesLocalhost(t *testing.T) {
	dir := t.TempDir()
	passwordFile := filepath.Join(dir, "fixture.pw")
	if err := os.WriteFile(passwordFile, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	source := Source{Type: "postgres", Socket: "/var/run/postgresql", Port: 5432, User: "backup", Database: "db", PasswordFile: passwordFile}
	plan, err := PrepareDump(source, "/usr/bin/watchet-agent", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Cleanup()
	contents, err := os.ReadFile(plan.Temp)
	if err != nil {
		t.Fatal(err)
	}
	want := "/var/run/postgresql:5432:db:backup:secret\nlocalhost:5432:db:backup:secret\n"
	if string(contents) != want {
		t.Fatalf("pgpass lines: %q", contents)
	}
}

// The role of setup reads every database: whoever listens on the port of a stopped server must not get its password.
func TestS5_DMP_9_BackupPasswordIsNeverSentInClearText(t *testing.T) {
	for _, tt := range []struct {
		host, user string
		want       bool
	}{
		{"127.0.0.1", "watchet_backup", true},
		{"localhost", "watchet_backup", true},
		{"::1", "watchet_backup", true},
		{"db.example.com", "watchet_backup", false},
		{"127.0.0.1", "reader", false},
		{"", "watchet_backup", false},
	} {
		source := Source{Type: "postgres", Host: tt.host, Port: 5432, User: tt.user, Database: "db"}
		if tt.host == "" {
			source.Socket = "/run/postgresql"
		}
		plan, err := PrepareDump(source, "", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(plan.Env, "PGREQUIREAUTH=!password"); got != tt.want {
			t.Errorf("%s at %q: %v", tt.user, tt.host, plan.Env)
		}
	}
}
