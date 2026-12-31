package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

const (
	// sqliteBusy is how long sqlite3 waits for another process's lock before it gives up.
	sqliteBusy = 30 * time.Second
	// sqliteReserve and a twentieth of the file system stay free after a copy.
	sqliteReserve = 1 << 30
)

// sqliteCommands are the arguments of one sqlite3 copy. A read transaction held during .backup keeps it from starting
// over at every commit of another process. In WAL mode it stops nobody; without WAL it locks the writers out until it is
// done, so the caller asks for it only in the last attempt (S5-DMP-1).
func sqliteCommands(target string, snapshot bool) []string {
	commands := []string{".timeout " + strconv.FormatInt(sqliteBusy.Milliseconds(), 10)}
	if snapshot {
		// sqlite_schema would be the newer name, which sqlite3 before 3.33 does not know.
		commands = append(commands, "BEGIN; SELECT count(*) FROM sqlite_master;")
	}
	return append(commands, ".backup "+strconv.Quote(target))
}

// attemptContext bounds an attempt that may start over for ever, so that the last one still has most of the time left.
func attemptContext(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	left := deadline.Sub(clock.Real().Now())
	if !ok || left <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, left/4)
}

// openLog reports whether a process has the WAL database open: its log is there.
func openLog(path string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	_, err = os.Lstat(resolved + "-wal")
	return err == nil
}

// checkSQLite refuses what sqlite3 would hang on or fill the disk with. A web application can write to the folder of
// its database: a named pipe there blocks whoever opens it.
func checkSQLite(path, tempDir string) error {
	info, err := os.Stat(path)
	if err != nil {
		return errors.New("cannot read the sqlite database")
	}
	if !info.Mode().IsRegular() {
		return errors.New("the sqlite database is not a regular file")
	}
	need := info.Size()
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		if wal, err := os.Lstat(resolved + "-wal"); err == nil {
			need += wal.Size()
		}
	}
	free, total, known := freeSpace(tempDir)
	// A small database on a nearly full disk is still copied: the reserve is never more than the copy itself.
	needed := float64(need) + min(float64(need), max(sqliteReserve, total/20))
	if known && free < needed {
		return fmt.Errorf("not enough free space in %s for a copy of the database: needs %s, free %s", tempDir, megabytes(needed), megabytes(free))
	}
	return nil
}

func megabytes(n float64) string { return strconv.FormatFloat(n/1e6, 'f', 1, 64) + " MB" }

// freeSpace returns bytes; known is false for a file system that does not tell them. A variable for the tests.
var freeSpace = func(dir string) (free, total float64, known bool) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, 0, false
	}
	// float64: the types of these fields differ between architectures.
	return float64(stat.Bavail) * float64(stat.Bsize), float64(stat.Blocks) * float64(stat.Bsize), true
}

// lockWatch passes sqlite3's messages on and notes that another process held the database.
type lockWatch struct {
	out    io.Writer
	locked bool
}

func (w *lockWatch) Write(p []byte) (int, error) {
	text := string(p)
	w.locked = w.locked || strings.Contains(text, "is locked") || strings.Contains(text, "is busy")
	if w.out == nil {
		return len(p), nil
	}
	return w.out.Write(p)
}
