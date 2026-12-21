package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/cli"
)

func TestS5_CLI_1_S5_CLI_2_S5_CLI_3_S5_CLI_4_S5_CLI_5_S14_STO_9_DumpOperations(t *testing.T) {
	m := &capture{}
	h := apptest.New(t, apptest.WithModules(m))
	dir := m.a.Config.DataDir
	h.Exec(t, "INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('ws','Workspace','ws',1,1)")
	h.Exec(t, `INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,updated)
VALUES ('repo','ws','server','Fixture','restic/server',1,1)`)
	const name = "c983c585ac3c40d95b04a83710fdcac0c1de4828c4701cee8368d0d014c8bb65"
	trash := filepath.Join(dir, "restic-trash", "server", "2026-01-10", "data")
	dest := filepath.Join(dir, "restic", "server", "data", name[:2], name)
	if err := os.MkdirAll(trash, 0o700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(trash, name)
	if err := os.WriteFile(original, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	mtime := time.Unix(2, 0)
	if err := os.Chtimes(original, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	run := func(want int, args ...string) string {
		t.Helper()
		out, errOut := new(bytes.Buffer), new(bytes.Buffer)
		cmd := append([]string{"--dir", dir, "--machine-url", "https://example.test", "dumps"}, args...)
		status := cli.Run(t.Context(), cmd, func(string) (string, bool) { return "", false }, strings.NewReader(""), out, errOut)
		if status != want {
			t.Fatalf("%v: exit %d, want %d (%s)", args, status, want, errOut)
		}
		return out.String()
	}
	if out := run(0, "repo", "list"); !strings.Contains(out, "Fixture") || !strings.Contains(out, "active") || !strings.Contains(out, "\tdisk\n") {
		t.Fatalf("repo list = %q", out)
	}
	if out := run(0, "trash", "list", "server"); !strings.Contains(out, "2026-01-10") {
		t.Fatalf("trash list = %q", out)
	}
	for _, want := range []struct{ action, target string }{
		{"backup_repo.list", ""}, {"backup_repo.trash_list", "repo"},
	} {
		rows := h.Read(t, "SELECT target_id FROM audit_log WHERE actor='cli' AND action=?", want.action)
		if len(rows) != 1 || rows[0]["target_id"] != want.target {
			t.Errorf("expected one audit row for %s, got %v", want.action, rows)
		}
	}
	run(0, "trash", "restore", "server", "--since", "2026-01-11")
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("since admitted older object: %v", err)
	}
	run(0, "trash", "restore", "server")
	info, err := os.Stat(dest)
	if err != nil || !info.ModTime().Equal(mtime) {
		t.Fatalf("restored file = %v %v", info, err)
	}
	if code := run(0, "repo", "read-token", "repo"); !strings.Contains(code, "RESTIC_REST_USERNAME=read-") ||
		!strings.Contains(code, "RESTIC_REST_PASSWORD=wtr_") {
		t.Fatal("missing token exports")
	}
	run(2, "repo", "purge", "repo")
	run(1, "repo", "purge", "repo", "--yes")
	h.Exec(t, "UPDATE backup_repos SET archived_ms=2,archived_reason='server_deleted' WHERE id='repo'")
	run(0, "repo", "purge", "repo", "--yes")
	if rows := h.Read(t, "SELECT id FROM backup_repos"); len(rows) != 0 {
		t.Fatalf("repo survived purge: %v", rows)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("purged file: %v", err)
	}
	for _, action := range []string{"backup_repo.read_token", "backup_repo.purge", "backup_repo.trash_restore"} {
		rows := h.Read(t, "SELECT meta FROM audit_log WHERE actor='cli' AND action=?", action)
		if len(rows) == 0 {
			t.Fatalf("missing CLI audit action %s", action)
		}
	}
}
