package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func sqlite3(t *testing.T) string {
	t.Helper()
	tool, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 is not installed")
	}
	return tool
}

func sqliteDatabase(t *testing.T, tool, mode string, rows int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.db")
	sql := fmt.Sprintf("PRAGMA journal_mode=%s; CREATE TABLE t(v); WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n "+
		"LIMIT %d) INSERT INTO t SELECT randomblob(200) FROM n;", mode, rows)
	if out, err := exec.CommandContext(t.Context(), tool, path, sql).CombinedOutput(); err != nil {
		t.Fatalf("seed: %v %s", err, out)
	}
	return path
}

func copySQLiteDatabase(ctx context.Context, t *testing.T, tool, path string) error {
	t.Helper()
	plan, err := PrepareDump(Source{Type: "sqlite", Path: path}, "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Cleanup()
	return plan.PrepareSQLite(ctx, filepath.Dir(tool), nil, io.Discard)
}

// A writer that commits all the time makes a plain .backup start over for ever.
func TestS5_DMP_1_SQLiteWrittenAllTheTime(t *testing.T) {
	tool := sqlite3(t)
	for _, mode := range []string{"WAL", "DELETE"} {
		t.Run(mode, func(t *testing.T) {
			path := sqliteDatabase(t, tool, mode, 100_000)
			writing, stop := context.WithCancel(t.Context())
			read, write, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			writer := exec.CommandContext(writing, tool, "-cmd", ".timeout 60000", path)
			writer.Stdin = read
			if err := writer.Start(); err != nil {
				t.Fatal(err)
			}
			_ = read.Close()
			fed := make(chan struct{})
			go func() {
				defer close(fed)
				for writing.Err() == nil {
					if _, err := io.WriteString(write, "UPDATE t SET v=randomblob(200) WHERE rowid=1;\n"); err != nil {
						return
					}
					time.Sleep(time.Millisecond)
				}
			}()
			defer func() { stop(); _ = write.Close(); <-fed; _ = writer.Wait() }()
			ctx, cancel := context.WithTimeout(t.Context(), 16*time.Second)
			defer cancel()
			if err := copySQLiteDatabase(ctx, t, tool, path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestS5_DMP_1_SQLiteLockedForAMoment(t *testing.T) {
	tool := sqlite3(t)
	path := sqliteDatabase(t, tool, "DELETE", 1)
	holder := exec.CommandContext(t.Context(), tool, path, "BEGIN EXCLUSIVE;", ".shell echo locked; sleep 2", "COMMIT;")
	out, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Wait() }()
	if _, err := io.ReadFull(out, make([]byte, len("locked"))); err != nil {
		t.Fatal(err)
	}
	if err := copySQLiteDatabase(t.Context(), t, tool, path); err != nil {
		t.Fatal(err)
	}
}

func TestS5_DMP_1_NamedPipeInPlaceOfTheDatabase(t *testing.T) {
	tool := sqlite3(t)
	path := filepath.Join(t.TempDir(), "app.db")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	failed := make(chan error, 1)
	go func() { failed <- copySQLiteDatabase(t.Context(), t, tool, path) }()
	select {
	case err := <-failed:
		if err == nil || err.Error() != "the sqlite database is not a regular file" {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the copy waits for the pipe's writer")
	}
	if state := restingWAL(path); state.path != "" {
		t.Fatalf("a pipe is taken for a database: %+v", state)
	}
}

func TestS5_DMP_8_FreeSpaceBeforeASQLiteCopy(t *testing.T) {
	previous := freeSpace
	defer func() { freeSpace = previous }()
	path := filepath.Join(t.TempDir(), "app.db")
	for name, size := range map[string]int64{path: 3 << 30, path + "-wal": 1 << 30} {
		if err := errors.Join(os.WriteFile(name, nil, 0o600), os.Truncate(name, size)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		free, total float64
		ok          bool
	}{
		{6 << 30, 20 << 30, true},    // 4 GiB and the 1 GiB reserve fit
		{4<<30 + 5, 20 << 30, false}, // the copy fits, the reserve does not
		{6 << 30, 100 << 30, false},  // a twentieth of a large disk stays free
		{3 << 30, 1000 << 30, false}, // the copy itself does not fit
		{9 << 30, 1000 << 30, true},  // the reserve is never more than the copy
	} {
		freeSpace = func(string) (float64, float64, bool) { return tt.free, tt.total, true }
		err := checkSQLite(path, "/cache/tmp")
		if (err == nil) != tt.ok {
			t.Errorf("free %.0f of %.0f: %v", tt.free, tt.total, err)
		}
		if err != nil && !strings.HasPrefix(err.Error(), "not enough free space in /cache/tmp for a copy of the database: needs ") {
			t.Error(err)
		}
	}
	// The check comes before sqlite3: there is none on this search path.
	freeSpace = func(string) (float64, float64, bool) { return 1, 1, true }
	plan, err := PrepareDump(Source{Type: "sqlite", Path: path}, "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Cleanup()
	if err := plan.PrepareSQLite(t.Context(), "", nil, io.Discard); err == nil || !strings.Contains(err.Error(), "not enough free space") {
		t.Fatal(err)
	}
}
