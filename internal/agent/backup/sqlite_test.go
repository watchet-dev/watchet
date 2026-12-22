package backup

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// walDatabase creates a WAL-mode database that nobody has open, in a directory the agent can only read. sqlite3
// removes the log with its last connection.
func walDatabase(t *testing.T, tool string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "a b?#%41")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "app.db")
	sql := "PRAGMA journal_mode=WAL; CREATE TABLE t(v); INSERT INTO t VALUES ('one'),('two');"
	if out, err := exec.CommandContext(t.Context(), tool, path, sql).CombinedOutput(); err != nil {
		t.Fatalf("seed: %v %s", err, out)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	for name, mode := range map[string]os.FileMode{path: 0o400, dir: 0o500} {
		if err := os.Chmod(name, mode); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestS5_DMP_1_IdleWALDatabaseInAReadOnlyDirectory(t *testing.T) {
	tool, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 is not installed")
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes to every directory")
	}
	path := walDatabase(t, tool)
	link := filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{"file": path, "symlink": link} {
		t.Run(name, func(t *testing.T) {
			plan, err := PrepareDump(Source{Type: "sqlite", Path: source}, "", t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer plan.Cleanup()
			var stderr strings.Builder
			if err := plan.PrepareSQLite(t.Context(), filepath.Dir(tool), nil, &stderr); err != nil {
				t.Fatalf("%v: %s", err, stderr.String())
			}
			rows, err := exec.CommandContext(t.Context(), tool, plan.Temp, "SELECT group_concat(v) FROM t").Output()
			if err != nil || strings.TrimSpace(string(rows)) != "one,two" {
				t.Fatalf("rows %q, %v", rows, err)
			}
		})
	}
}

// A copy that ignores the log is good only while the database rests: a write during it, or an application that comes
// back, means another copy.
func TestS5_DMP_1_IdleWALCopyIsRepeatedAfterAChange(t *testing.T) {
	for name, tc := range map[string]struct {
		change, want string
		fails        bool
	}{
		"nothing changes":         {"", "immutable\n", false},
		"written once":            {`[ "$n" = 1 ] && printf x >> "$DB"`, "immutable\nimmutable\n", false},
		"application comes back":  {`: > "$DB-wal"`, "immutable\nplain\n", false},
		"written during each try": {`printf x >> "$DB"`, "immutable\nimmutable\nimmutable\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			db, log := filepath.Join(dir, "app.db"), filepath.Join(dir, "log")
			header := []byte("SQLite format 3\x00\x10\x00\x02\x02")
			if err := os.WriteFile(db, header, 0o600); err != nil {
				t.Fatal(err)
			}
			writeExecutable(t, filepath.Join(dir, "sqlite3"), `
[ "$1" = -bail ] || { printf 'ok\n'; exit 0; }
case "$2" in file:*immutable=1) echo immutable;; *) echo plain;; esac >> "$LOG"
n=$(wc -l < "$LOG")
`+tc.change+"\nexit 0\n")
			plan, err := PrepareDump(Source{Type: "sqlite", Path: db}, "", t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer plan.Cleanup()
			err = plan.PrepareSQLite(t.Context(), dir, []string{"DB=" + db, "LOG=" + log, "PATH=" + os.Getenv("PATH")}, io.Discard)
			calls, _ := os.ReadFile(log)
			if string(calls) != tc.want || (err != nil) != tc.fails {
				t.Fatalf("copies %q, error %v", calls, err)
			}
		})
	}
}
