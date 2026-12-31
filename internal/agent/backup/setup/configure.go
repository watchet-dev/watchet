package setup

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

const (
	rejectRules = "host all watchet_backup 0.0.0.0/0 reject\nhost all watchet_backup ::/0 reject"
	// loopbackRules stand above rejectRules, which cover the loopback too: a dump of a database on the host may use it.
	loopbackRules = "host all watchet_backup 127.0.0.1/32 scram-sha-256\nhost all watchet_backup ::1/128 scram-sha-256"
	// setupGrace covers the grace dump-check gives to its own tool.
	setupGrace = 10 * time.Second
)

func rejectLines(server databaseServer) string {
	if server.Container != "" {
		return rejectRules
	}
	return loopbackRules + "\n" + rejectRules
}

func (o Options) configure(ctx context.Context, in *bufio.Reader, candidates []candidate, indices []int, opts flags, existingPassword string) ([]backup.Source, bool, int) {
	var completed []backup.Source
	var restart bool
	status := 0
	groups := make(map[string][]candidate)
	var order []string
	for _, index := range indices {
		item := candidates[index]
		if item.source.Type == "sqlite" {
			changed, err := o.sqliteAccess(ctx, item, in, opts)
			if err != nil {
				fmt.Fprintf(o.Out, "%s: %s\n", item.source.Name, err)
				status = max(status, 1)
				continue
			}
			restart = restart || changed
			completed = append(completed, item.source)
			continue
		}
		key := item.server.key()
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], item)
	}
	manual := 0
	for _, key := range order {
		if groups[key][0].server.Manual {
			manual++
		}
	}
	for _, key := range order {
		items := groups[key]
		server := items[0].server
		opts := opts
		if opts.existing != "" && !o.accepts(server, opts.file, manual) {
			opts.existing = ""
		}
		sources := make([]backup.Source, 0, len(items))
		for _, item := range items {
			sources = append(sources, item.source)
		}
		finished, code := o.configureDatabase(ctx, server, sources, opts, existingPassword)
		status = max(status, code)
		if len(finished) != 0 {
			finished, code = o.keepEntries(finished, opts)
			status = max(status, code)
		}
		completed = append(completed, finished...)
	}
	return completed, restart, status
}

// accepts reports whether a server may get the password given with --existing-user. A server found only through a
// project's dotenv file may be anybody's program: it gets the password saved for itself, or one from outside the secrets
// directory when no other server without admin access was selected.
func (o Options) accepts(server databaseServer, file string, manual int) bool {
	if server.Container != "" || server.Socket != "" {
		return true
	}
	if absolute, err := filepath.Abs(file); err == nil {
		file = absolute
	}
	if filepath.Dir(file) == filepath.Clean(o.secretDir()) {
		return filepath.Base(file) == server.key()+".pw"
	}
	return manual == 1
}

func (o Options) configureDatabase(ctx context.Context, server databaseServer, sources []backup.Source, opts flags, existingPassword string) ([]backup.Source, int) {
	plan := o.planGrant(ctx, server, sources, opts)
	missingDatabase := slices.ContainsFunc(sources, func(source backup.Source) bool { return source.Database == "" })
	if plan.Unsafe {
		fmt.Fprintf(o.Out, "%s: %s\n", server.label(), backup.MaskOutput(plan.Issue, plan.Password, server.Env["MYSQL_ROOT_PASSWORD"], server.Env["MARIADB_ROOT_PASSWORD"]))
		if server.Kind == "postgres" {
			fmt.Fprintln(o.Out, "Put these lines first in pg_hba.conf and reload PostgreSQL")
			fmt.Fprintln(o.Out, plan.Lines)
			fmt.Fprintln(o.Out, "SELECT pg_reload_conf();")
		}
		return nil, 3
	}
	for _, note := range plan.Notes {
		fmt.Fprintf(o.Out, "%s: %s\n", server.label(), note)
	}
	if opts.dryRun {
		o.printPlan(server, plan)
		if plan.Manual && (opts.existing == "" || missingDatabase) {
			return nil, 3
		}
		return nil, 0
	}
	password, dbUser := plan.Password, backupUser
	if !plan.Manual {
		sql, err := server.grantSQL(plan.SQL, plan.Password, plan.Password)
		if err == nil {
			_, err = o.query(ctx, server, "", sql)
		}
		if err != nil {
			plan.Manual = true
			if plan.Issue == "" {
				plan.Issue = "backup role or grants could not be applied"
			}
		}
	}
	if plan.Manual {
		if opts.existing == "" || missingDatabase {
			o.printManual(server, sources, plan, opts.rotate)
			return nil, 3
		}
		password, dbUser = existingPassword, opts.existing
		// The grant SQL printManual left behind holds the password and is no longer needed.
		_ = os.Remove(filepath.Join(o.secretDir(), server.key()+".sql"))
	}
	passwordPath := ""
	if password != "" {
		name := server.key() + ".pw"
		passwordPath = filepath.Join(o.secretDir(), name)
		previous, err := readFile(passwordPath)
		if err != nil || strings.TrimSuffix(string(previous), "\n") != password {
			if err := o.writeSecret(name, password+"\n"); err != nil {
				return nil, o.fail("cannot write database password")
			}
		}
	}
	for i := range sources {
		sources[i].User, sources[i].PasswordFile = dbUser, passwordPath
		if plan.Connect != nil && !plan.Manual && !listed(opts.previous, sources[i].Name) {
			plan.Connect(&sources[i])
		}
	}
	return sources, 0
}

// keepEntries gives configured sources that databases.yaml already lists their own user and password file, which the
// agent goes on using, and brings those files up to date after the backup user got a new password (S5-SET-14). An
// entry it cannot bring up to date is left out, with the lines to change printed.
func (o Options) keepEntries(configured []backup.Source, opts flags) ([]backup.Source, int) {
	account, path, server := configured[0].User, configured[0].PasswordFile, applicationServerKey(configured[0])
	password, changed := []byte(nil), path != "" && (opts.rotate || opts.existing != "")
	if changed {
		var err error
		if password, err = readFile(path); err != nil {
			return nil, o.fail("cannot read database password")
		}
	}
	status := 0
	for _, entry := range opts.previous {
		if applicationServerKey(entry) != server || o.ofItsOwn(entry) && filepath.Clean(entry.PasswordFile) != path {
			continue
		}
		i := slices.IndexFunc(configured, func(source backup.Source) bool { return source.Name == entry.Name })
		current := entry.User == account && filepath.Clean(entry.PasswordFile) == path
		if changed && entry.Error == "" && !current && (i >= 0 || entry.User == account) {
			if entry.User != account || entry.PasswordFile == "" || o.sharedSecret(entry, opts.previous) {
				fmt.Fprintf(o.Out, "%s: databases.yaml keeps its own user or password file for this source.\n"+
					"Change its lines to these, then run the command again:\n\n    user: %s\n    password_file: %s\n\n",
					entry.Name, quotedYAML(account), quotedYAML(path))
				status = 3
				if i >= 0 {
					configured = slices.Delete(configured, i, i+1)
				}
				continue
			}
			if err := o.atomicWrite(filepath.Clean(entry.PasswordFile), password); err != nil {
				return nil, o.fail("cannot write database password")
			}
		}
		if i >= 0 {
			configured[i] = entry
		}
	}
	return configured, status
}

// ofItsOwn reports that an entry names the password file of a server found by its port (S5-SET-9). It may have the
// default port beside a MySQL socket, so its applicationServerKey is the same as that of the socket's server.
func (o Options) ofItsOwn(entry backup.Source) bool {
	return entry.Host != "" && filepath.Clean(entry.PasswordFile) ==
		filepath.Join(o.secretDir(), "host-"+entry.Type+"-"+strconv.Itoa(entry.Port)+".pw")
}

// sharedSecret reports that an entry's password file also holds another account's password or the repository's.
func (o Options) sharedSecret(entry backup.Source, entries []backup.Source) bool {
	path := filepath.Clean(entry.PasswordFile)
	return path == filepath.Join(o.secretDir(), "restic.pw") || slices.ContainsFunc(entries, func(other backup.Source) bool {
		return other.PasswordFile != "" && filepath.Clean(other.PasswordFile) == path &&
			(other.User != entry.User || applicationServerKey(other) != applicationServerKey(entry))
	})
}

// printManual saves the password and the ready SQL next to the other secrets and prints the steps
// that apply them, so nothing has to be edited by hand. A rerun reuses the saved password.
func (o Options) printManual(server databaseServer, sources []backup.Source, plan grantPlan, rotate bool) {
	if plan.Issue == errPasswordMissing.Error() {
		// A new password here would not reach the existing user (CREATE USER IF NOT EXISTS keeps the old one).
		fmt.Fprintf(o.Out, "%s: %s\n\nRun this command to give it a new password:\n\nsudo watchet-agent backup setup --rotate\n", server.label(), plan.Issue)
		return
	}
	password := plan.Password
	if password == "<password>" {
		var err error
		if password, err = o.databasePassword(server, rotate, false); err != nil {
			o.printPlan(server, plan)
			return
		}
	}
	sql, err := server.grantSQL(plan.SQL, "<password>", password)
	if err != nil {
		o.printPlan(server, plan)
		return
	}
	name := server.key()
	if o.writeSecret(name+".pw", password+"\n") != nil || o.writeSecret(name+".sql", sql) != nil {
		o.printPlan(server, plan)
		return
	}
	if plan.Issue != "" {
		fmt.Fprintf(o.Out, "%s: %s\n", server.label(), backup.MaskOutput(plan.Issue, password, server.Env["MYSQL_ROOT_PASSWORD"], server.Env["MARIADB_ROOT_PASSWORD"]))
	}
	dir := o.secretDir()
	fmt.Fprint(o.Out, manualSteps(server, sources, filepath.Join(dir, name+".sql"), filepath.Join(dir, name+".pw")))
}

func (o Options) printPlan(server databaseServer, plan grantPlan) {
	if plan.Issue != "" {
		fmt.Fprintf(o.Out, "%s: %s\n", server.label(), backup.MaskOutput(plan.Issue, plan.Password, server.Env["MYSQL_ROOT_PASSWORD"], server.Env["MARIADB_ROOT_PASSWORD"]))
	}
	if plan.SQL != "" {
		sql := plan.SQL
		if plan.Password != "" {
			sql = strings.ReplaceAll(sql, sqlString(strings.ReplaceAll(plan.Password, `\`, `\\`)), "'<password>'")
			sql = strings.ReplaceAll(sql, sqlString(plan.Password), "'<password>'")
			sql = strings.ReplaceAll(sql, plan.Password, "<password>")
		}
		fmt.Fprint(o.Out, sql)
	}
	if plan.Manual {
		if server.Kind == "postgres" {
			fmt.Fprintln(o.Out, rejectLines(server))
		}
		command := "sudo watchet-agent backup setup --existing-user watchet_backup --password-file <f>"
		if server.Manual {
			command += " --database <database>"
		}
		fmt.Fprintln(o.Out, command)
	}
}

func (o Options) sqliteAccess(ctx context.Context, item candidate, in *bufio.Reader, opts flags) (bool, error) {
	files, err := openSQLite(item.project, item.relative, item.source.Path)
	if err != nil {
		return false, err
	}
	defer func() {
		for _, file := range files {
			_ = file.Close()
		}
	}()
	stat := files[0].stat
	group, err := user.LookupGroupId(strconv.FormatUint(uint64(stat.Gid), 10))
	if err != nil {
		return false, errors.New("SQLite database group is unavailable")
	}
	owner, err := user.LookupId(strconv.FormatUint(uint64(stat.Uid), 10))
	ownerPrimary := err == nil && owner.Gid == group.Gid
	confirm, err := sqliteGroupCheck(stat.Gid, group.Name, ownerPrimary)
	if err != nil {
		return false, err
	}
	fmt.Fprintf(o.Out, "Add watchet-agent to %s and grant group access to %s and its SQLite files\n", shown(group.Name), item.source.Path)
	if confirm {
		fmt.Fprintf(o.Out, "%s is neither the primary group of the file's owner nor a web server group\n", shown(group.Name))
	}
	if opts.dryRun {
		return false, nil
	}
	if err := o.confirmSQLite(in, group.Name, confirm, opts.yes); err != nil {
		return false, err
	}
	for _, file := range files {
		if err := file.Chmod(file.info.Mode() | file.mode); err != nil {
			return false, errors.New("cannot grant SQLite group permissions")
		}
	}
	// The membership comes last, so a refused grant never leaves the agent in the group.
	return o.sqliteGroup(ctx, group.Name, stat.Gid)
}

// sqliteFile is an open SQLite file or its directory and the group mode it receives. The changes go through the
// descriptor, so they reach exactly the file that was checked.
type sqliteFile struct {
	*os.File
	info os.FileInfo
	stat *syscall.Stat_t
	mode os.FileMode
}

// openSQLite opens the database, its -wal and -shm files and its directory. The path must still resolve to what
// discovery checked, and every open stays inside the project (os.Root), so a directory below the project swapped
// for a symlink in the meantime cannot redirect the changes. A file with another hard link is refused: the link
// may lead to a file outside the project.
func openSQLite(project, relative, path string) (files []sqliteFile, err error) {
	root, current, issue := resolveSQLite(project, path)
	if issue != "" || root != project || current != relative {
		return nil, errors.New("SQLite database file changed since discovery")
	}
	projectRoot, err := os.OpenRoot(project)
	if err != nil {
		return nil, errors.New("SQLite database file is unavailable")
	}
	defer projectRoot.Close()
	dir, err := projectRoot.OpenRoot(filepath.Dir(relative))
	if err != nil {
		return nil, errors.New("SQLite database file is unavailable")
	}
	defer dir.Close()
	defer func() {
		if err != nil {
			for _, file := range files {
				_ = file.Close()
			}
		}
	}()
	name := filepath.Base(relative)
	for _, entry := range []struct {
		name string
		mode os.FileMode
	}{{name, 0o040}, {name + "-wal", 0o040}, {name + "-shm", 0o060}, {".", 0o050}} {
		file, err := openSQLiteFile(dir, entry.name, entry.mode)
		if errors.Is(err, os.ErrNotExist) && entry.name != name && entry.name != "." {
			continue
		}
		switch {
		case errors.Is(err, errHardLink):
			return files, fmt.Errorf("refused, %s has another hard link", entry.name)
		case err != nil && len(files) == 0:
			return files, fmt.Errorf("SQLite database file is unavailable: %w", err)
		case err != nil:
			return files, fmt.Errorf("cannot grant SQLite group permissions: %w", err)
		}
		files = append(files, file)
	}
	return files, nil
}

var errHardLink = errors.New("the file has another hard link")

func openSQLiteFile(dir *os.Root, name string, mode os.FileMode) (sqliteFile, error) {
	// O_NONBLOCK keeps a FIFO named like the database from blocking setup.
	file, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return sqliteFile{}, err
	}
	info, err := file.Stat()
	stat, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case err != nil || !ok:
		err = errors.New("cannot read the file status")
	case name == "." && !info.IsDir(), name != "." && !info.Mode().IsRegular():
		err = errors.New("not a regular file")
	case name != "." && stat.Nlink > 1:
		err = errHardLink
	}
	if err != nil {
		_ = file.Close()
		return sqliteFile{}, err
	}
	return sqliteFile{file, info, stat, mode}, nil
}

// confirmSQLite asks before the permission changes. A group that needs confirmation is accepted only when the
// operator types its name; --yes cannot confirm it.
func (o Options) confirmSQLite(in *bufio.Reader, group string, confirm, yes bool) error {
	switch {
	case confirm && yes:
		return fmt.Errorf("SQLite database group %s needs confirmation; rerun setup without --yes and type the group name", shown(group))
	case confirm:
		fmt.Fprintf(o.Out, "Type the group name %s to apply these permissions:\n", shown(group))
	case yes:
		return nil
	default:
		fmt.Fprintln(o.Out, "Apply these permissions? [y/N]")
	}
	answer, err := scanAnswer(in)
	if err != nil || confirm && answer != group || !confirm && !strings.EqualFold(answer, "y") {
		return errors.New("SQLite permission changes declined")
	}
	return nil
}

// privilegedGroups grant access beyond one application's files: secrets, raw disks, logs, root-equivalent
// tools. They are refused even when the operator confirms them.
var privilegedGroups = []string{
	"adm", "admin", "disk", "docker", "gshadow", "incus-admin", "kmem", "libvirt", "lxd", "mem", "shadow",
	"staff", "sudo", "sys", "systemd-journal", "tty", "utmp", "wheel",
}

// webServerGroups hold the application files of a typical web host.
var webServerGroups = []string{"www-data", "nginx", "apache", "http"}

// sqliteGroupCheck decides whether the agent may join a SQLite database's group (owner, 2026-12-16): root and the
// privileged groups never; the primary group of the file's owner and a web server group as they are; any other group
// only after the operator confirms it by typing its name.
func sqliteGroupCheck(gid uint32, name string, ownerPrimary bool) (confirm bool, err error) {
	switch {
	case gid == 0 || name == "root":
		return false, errors.New("SQLite database belongs to group root")
	case slices.Contains(privilegedGroups, name):
		// Joining a group such as shadow would give the agent far more than this database.
		return false, errors.New("SQLite database belongs to a privileged group")
	}
	return !ownerPrimary && !slices.Contains(webServerGroups, name), nil
}

func (o Options) sqliteGroup(ctx context.Context, group string, gid uint32) (bool, error) {
	if o.TestMode {
		fmt.Fprintln(o.Out, "usermod -a -G "+group+" watchet-agent (skipped in test mode)")
		return false, nil
	}
	credential, err := userCredentials("watchet-agent")
	if err != nil {
		return false, errors.New("watchet-agent user is unavailable")
	}
	if credential.Gid == gid || slices.Contains(credential.Groups, gid) {
		return false, nil
	}
	code, err := o.run(ctx, backup.LocalCommand{Argv: []string{"usermod", "-a", "-G", group, "watchet-agent"}, Search: o.Search, Env: o.localEnv()})
	if code != 0 || err != nil {
		return false, errors.New("cannot add watchet-agent to database group")
	}
	return true, nil
}

func (o Options) reload(ctx context.Context, restart bool) error {
	action := "reload"
	if restart {
		action = "restart"
	}
	if o.TestMode {
		fmt.Fprintln(o.Out, "systemctl "+action+" watchet-agent (skipped in test mode)")
		return nil
	}
	if _, err := os.Stat("/run/systemd/system"); errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(o.Out, "systemd is absent; agent reload skipped")
		return nil
	}
	command := backup.LocalCommand{Argv: []string{"systemctl", action, "watchet-agent"}, Search: o.Search, Env: o.localEnv()}
	if code, err := o.run(ctx, command); err != nil || code != 0 {
		return fmt.Errorf("cannot %s watchet-agent", action)
	}
	return nil
}

type countOutput int64

func (c *countOutput) Write(p []byte) (int, error) { *c += countOutput(len(p)); return len(p), nil }

func (o Options) testDump(ctx context.Context, source backup.Source) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	started := o.Now()
	tool, version, err := o.dumpTool(ctx, source)
	if err != nil {
		fmt.Fprintf(o.Out, "%s: %s\n", source.Name, err)
		return false
	}
	source.Tool = tool
	var credential *syscall.Credential
	if !o.TestMode {
		credential, err = userCredentials("watchet-agent")
		if err != nil {
			fmt.Fprintf(o.Out, "%s: watchet-agent user is unavailable\n", source.Name)
			return false
		}
	}
	// Not /tmp, which is often kept in memory: a SQLite dump starts with a copy of the whole database.
	private, err := os.MkdirTemp("/var/tmp", "watchet-setup-")
	if err != nil {
		fmt.Fprintf(o.Out, "%s: cannot prepare test dump directory\n", source.Name)
		return false
	}
	defer func() { _ = os.RemoveAll(private) }()
	tempDir := filepath.Join(private, "dump")
	plan, err := backup.PrepareDump(source, o.Self, tempDir)
	if err != nil {
		fmt.Fprintf(o.Out, "%s: cannot prepare test dump\n", source.Name)
		return false
	}
	if plan.Temp != "" && credential != nil {
		if err := allowTestDumpAccess(private, tempDir, plan.Temp, credential); err != nil {
			fmt.Fprintf(o.Out, "%s: cannot assign test file to watchet-agent\n", source.Name)
			return false
		}
	}
	var diagnostics limitedOutput
	var size countOutput
	// The test dump runs as the service account, so it gets that account's own home, as every nightly dump does.
	env := append([]string{"PATH=" + o.Search, "HOME=" + o.Cache, "GOGC=50"}, plan.Env...)
	argv := []string{o.Self, "dump-check", "--type", source.Type}
	if source.Type == "sqlite" {
		if err := plan.PrepareSQLiteAs(ctx, o.Search, env, &diagnostics, credential); err != nil {
			fmt.Fprintf(o.Out, "%s: %s\n", source.Name, err)
			return false
		}
		argv = append(argv, "--file", plan.Temp)
	} else {
		argv = append(append(argv, "--"), plan.Argv...)
	}
	code, err := o.run(ctx, backup.LocalCommand{Argv: argv, Search: o.Search, Env: env, User: credential, Stdout: &size, Stderr: &diagnostics, Grace: setupGrace})
	if err != nil || code != 0 {
		var password string
		if source.PasswordFile != "" {
			value, _ := readFile(source.PasswordFile)
			password = strings.TrimSuffix(string(value), "\n")
		}
		fmt.Fprintf(o.Out, "%s: test dump failed (exit %d) %s\n", source.Name, code, backup.MaskOutput(diagnostics.String(), password))
		return false
	}
	fmt.Fprintf(o.Out, "%s (%s): ok, %.1f MB, %.1f s\n", source.Name, version, float64(size)/1e6, o.Now().Sub(started).Seconds())
	return true
}

func allowTestDumpAccess(private, tempDir, tempFile string, user *syscall.Credential) error {
	if err := assignDumpOwner(tempFile, user); err != nil {
		return err
	}
	if err := assignDumpOwner(tempDir, user); err != nil {
		return err
	}
	parent, err := os.Open(private)
	if err != nil {
		return err
	}
	// The agent can traverse the root-owned parent after the artifacts are assigned.
	return errors.Join(parent.Chmod(0o711), parent.Close())
}

func assignDumpOwner(path string, user *syscall.Credential) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(file.Chown(int(user.Uid), int(user.Gid)), file.Close())
}

func (o Options) dumpTool(ctx context.Context, source backup.Source) (string, string, error) {
	tools := []string{"pg_dump"}
	switch source.Type {
	case "sqlite":
		tools = []string{"sqlite3"}
	case "mysql":
		tools = []string{"mariadb-dump", "mysqldump"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	probe := backup.ToolProbe(o.Docker, o.Search)
	for _, tool := range tools {
		version, err := probe(ctx, source, tool)
		if err == nil {
			return tool, version, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", "", fmt.Errorf("%s version check failed", tool)
		}
	}
	return "", "", fmt.Errorf("%s not found", tools[0])
}
