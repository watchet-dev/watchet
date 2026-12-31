package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

type DumpPlan struct {
	Argv, Env []string
	Temp      string
	secrets   []string
	sqlite    string // the path of a SQLite database
}

func (p DumpPlan) Cleanup() {
	if p.Temp != "" {
		_ = os.Remove(p.Temp)
	}
}

func (p DumpPlan) PrepareSQLite(ctx context.Context, search string, env []string, stderr io.Writer) error {
	return p.PrepareSQLiteAs(ctx, search, env, stderr, nil)
}

func (p DumpPlan) PrepareSQLiteAs(ctx context.Context, search string, env []string, stderr io.Writer, user *syscall.Credential) error {
	command := LocalCommand{Argv: p.Argv, Search: search, Env: env, Stderr: stderr, User: user}
	if err := p.copySQLite(ctx, command); err != nil {
		return err
	}
	var output firstLine
	command.Argv, command.Stdout = []string{"sqlite3", p.Temp, "PRAGMA integrity_check"}, &output
	if code, err := command.Run(ctx); err != nil || code != 0 {
		return fmt.Errorf("sqlite integrity check failed with code %d", code)
	}
	if strings.TrimSpace(output.String()) != "ok" {
		return errors.New("sqlite integrity check failed")
	}
	return nil
}

const sqliteAttempts = 3

// copySQLite runs the plan's .backup. The last connection to a WAL database removes the log, and sqlite3 would have to
// create it again, which the agent's read access does not allow. Such a database is read as an immutable file, and the
// copy counts only when the database did not change meanwhile. A database without WAL that is written all the time is
// locked against writers for the last attempt: the others would start over for ever (S5-DMP-1).
func (p DumpPlan) copySQLite(ctx context.Context, command LocalCommand) error {
	if err := checkSQLite(p.sqlite, filepath.Dir(p.Temp)); err != nil {
		return err
	}
	stderr := command.Stderr
	last := false
	for attempt := range sqliteAttempts {
		if err := os.Truncate(p.Temp, 0); err != nil {
			return errors.New("cannot prepare the sqlite copy")
		}
		last = last || attempt == sqliteAttempts-1
		before := restingWAL(p.sqlite)
		// In WAL mode the read transaction blocks nobody. An immutable file has no other process to wait for: its copy
		// never starts over and needs neither the transaction nor a limit of its own.
		snapshot := before.path == "" && (last || openLog(p.sqlite))
		command.Argv = append(slices.Clone(p.Argv), sqliteCommands(p.Temp, snapshot)...)
		if before.path != "" {
			uri := url.URL{Scheme: "file", Path: before.path, RawQuery: "mode=ro&immutable=1"}
			command.Argv[2] = uri.String()
		}
		watch := &lockWatch{out: stderr}
		command.Stderr = watch
		bounded, cancel := ctx, context.CancelFunc(func() {})
		if !snapshot && before.path == "" {
			bounded, cancel = attemptContext(ctx)
		}
		code, err := command.Run(bounded)
		expired := bounded.Err() != nil
		cancel()
		done := err == nil && code == 0
		after := restingWAL(p.sqlite)
		switch {
		case done && (before.path == "" || after == before):
			return nil
		case last && watch.locked:
			return errors.New("the sqlite database is locked by another process")
		case ctx.Err() != nil || !done && after == before && !watch.locked && !expired:
			return fmt.Errorf("sqlite backup failed with code %d", code)
		}
		last = expired // another try without the lock would run out of time as well
	}
	return errors.New("the sqlite database keeps changing while it is copied")
}

// walState identifies the contents of a WAL database that nobody has open; path is empty for any other database.
type walState struct {
	path           string
	size, modified int64
}

func restingWAL(path string) walState {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return walState{}
	}
	if _, err := os.Lstat(resolved + "-wal"); !errors.Is(err, os.ErrNotExist) {
		return walState{}
	}
	// O_NONBLOCK: opening a named pipe would wait for its writer, and nothing could end that wait.
	file, err := os.OpenFile(resolved, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return walState{}
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return walState{}
	}
	// Bytes 18 and 19 of the header are the write and read versions, 2 in WAL mode.
	var header [20]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || header[18] != 2 || header[19] != 2 {
		return walState{}
	}
	// Not the size and time from before the read: a commit in between has to show.
	if info, err = file.Stat(); err != nil {
		return walState{}
	}
	return walState{resolved, info.Size(), info.ModTime().UnixNano()}
}

// CleanTemp clears abandoned files from the backup module's temp directory.
func CleanTemp(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "dump-") && !entry.IsDir() {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

var (
	pgPassEscaper = strings.NewReplacer(`\`, `\\`, `:`, `\:`)
	pgConnEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	mySQLEscaper  = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
)

func PrepareDump(source Source, self, tempDir string) (DumpPlan, error) {
	var plan DumpPlan
	if source.Error != "" {
		return plan, errors.New(source.Error)
	}
	var password string
	if source.PasswordFile != "" {
		value, err := os.ReadFile(source.PasswordFile)
		if err != nil {
			return plan, fmt.Errorf("cannot read database password: %w", err)
		}
		password = strings.TrimSuffix(strings.TrimSuffix(string(value), "\n"), "\r")
		plan.secrets = []string{password}
	}
	var contents string
	var err error
	switch source.Type {
	case "postgres":
		base := []string{"pg_dump", "-Fc", "--no-owner"}
		database := "dbname='" + pgConnEscaper.Replace(source.Database) + "'"
		if source.Docker != "" {
			plan.Argv = []string{self, "docker-exec"}
			if source.PasswordFile != "" {
				plan.Argv = append(plan.Argv, "--env", "PGPASSWORD")
				plan.Env = []string{"PGPASSWORD=" + password}
			}
			plan.Argv = append(plan.Argv, source.Docker, "--")
			plan.Argv = append(plan.Argv, append(base, "-U", source.User, "-d", database)...)
			return plan, nil
		}
		host := source.Host
		if host == "" {
			host = source.Socket
		}
		port := strconv.Itoa(source.Port)
		plan.Argv = append(base, "-h", host, "-p", port, "-U", source.User, "-d", database)
		fields := []string{host, port, source.Database, source.User, password}
		for i := range fields {
			fields[i] = pgPassEscaper.Replace(fields[i])
		}
		contents = strings.Join(fields, ":") + "\n"
		if source.Host == "" {
			// libpq looks up its default socket directory as "localhost".
			contents += "localhost:" + strings.Join(fields[1:], ":") + "\n"
		}
		plan.Temp, err = createTemp(tempDir, contents)
		plan.Env = []string{"PGPASSFILE=" + plan.Temp}
		if source.User == "watchet_backup" && IsLoopback(source.Host) {
			// While the database is down any local program can listen on its port and ask for the password in clear
			// text. The role reads every database, so it never sends it that way (S5-DMP-9; libpq 16 and newer).
			plan.Env = append(plan.Env, "PGREQUIREAUTH=!password")
		}
	case "mysql":
		options := []string{"--single-transaction", "--quick", "--no-tablespaces", "--routines", "--triggers", "--events", source.Database}
		if source.Docker != "" {
			plan.Argv = append([]string{self, "docker-exec", "--env", "MYSQL_PWD", source.Docker, "--", source.Tool, "--user=" + source.User}, options...)
			plan.Env = []string{"MYSQL_PWD=" + password}
			return plan, nil
		}
		contents = "[client]\n" + mysqlOption("user", source.User) + mysqlOption("password", password)
		if source.Socket != "" {
			contents += mysqlOption("socket", source.Socket)
		} else {
			contents += mysqlOption("host", source.Host) + mysqlOption("port", strconv.Itoa(source.Port))
		}
		plan.Temp, err = createTemp(tempDir, contents)
		plan.Argv = append([]string{source.Tool, "--defaults-extra-file=" + plan.Temp}, options...)
	case "sqlite":
		plan.Temp, err = createTemp(tempDir, "")
		plan.sqlite = source.Path
		plan.Argv = []string{"sqlite3", "-bail", source.Path} // copySQLite adds the commands
	default:
		return DumpPlan{}, errors.New("unknown database source type")
	}
	if err != nil {
		return DumpPlan{}, err
	}
	return plan, nil
}

// IsLoopback reports whether a source's host is this machine.
func IsLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

func mysqlOption(key, value string) string { return key + `="` + mySQLEscaper.Replace(value) + "\"\n" }

func createTemp(dir, data string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, "dump-")
	if err != nil {
		return "", err
	}
	_, writeErr := file.WriteString(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

// DumpCheck copies a dump to stdout and returns a CLI exit code after checking framing.
func DumpCheck(ctx context.Context, args []string, search string, out, errOut io.Writer) int {
	if len(args) < 4 || args[0] != "--type" || !reportableType(args[1]) ||
		(args[2] != "--" && (args[2] != "--file" || len(args) != 4)) {
		fmt.Fprintln(errOut, "usage: watchet-agent dump-check --type postgres|mysql|sqlite (--file PATH | -- COMMAND)")
		return 2
	}
	marks := &dumpMarks{out: out}
	var err error
	if args[2] == "--file" {
		stream, openErr := openDumpFile(args[3])
		if openErr != nil {
			fmt.Fprintln(errOut, "cannot open dump stream")
			return 2
		}
		_, err = io.CopyBuffer(marks, struct{ io.Reader }{stream}, make([]byte, 256<<10))
		_ = stream.Close()
	} else {
		var code int
		// Keep the dump tool in restic's process group so timeout signals reach it.
		code, err = LocalCommand{Argv: args[3:], Search: search, Stdout: marks, Stderr: errOut, Grace: toolGrace}.run(ctx, false)
		if code != 0 {
			fmt.Fprintf(errOut, "dump tool exited with code %d\n", code)
			return 2
		}
	}
	if err != nil {
		fmt.Fprintln(errOut, "cannot copy dump stream")
		return 2
	}
	if missing := marks.check(args[1]); missing != "" {
		fmt.Fprintln(errOut, "framing check failed:", missing)
		return 3
	}
	return 0
}

func openDumpFile(name string) (*os.File, error) {
	path, err := filepath.EvalSymlinks(name)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(filepath.Base(path))
}

type dumpMarks struct {
	out     io.Writer
	head    [16]byte
	tail    [4096]byte
	headLen int
	tailLen int
}

func (m *dumpMarks) Write(p []byte) (int, error) {
	m.headLen += copy(m.head[m.headLen:], p)
	if len(p) >= len(m.tail) {
		m.tailLen = copy(m.tail[:], p[len(p)-len(m.tail):])
	} else {
		overflow := max(0, m.tailLen+len(p)-len(m.tail))
		m.tailLen -= overflow
		copy(m.tail[:], m.tail[overflow:overflow+m.tailLen])
		m.tailLen += copy(m.tail[m.tailLen:], p)
	}
	return m.out.Write(p)
}

func (m *dumpMarks) check(typ string) string {
	switch typ {
	case "postgres":
		if !bytes.HasPrefix(m.head[:m.headLen], []byte("PGDMP")) {
			return "missing head"
		}
	case "sqlite":
		if !bytes.HasPrefix(m.head[:m.headLen], []byte("SQLite format 3\x00")) {
			return "missing head"
		}
	case "mysql":
		tail := bytes.TrimRight(m.tail[:m.tailLen], " \t\r\n")
		line := tail[bytes.LastIndexByte(tail, '\n')+1:]
		if !bytes.HasPrefix(line, []byte("-- Dump completed")) {
			return "missing trailer"
		}
	}
	return ""
}
