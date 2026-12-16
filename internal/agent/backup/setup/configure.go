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

const rejectRules = "host all watchet_backup 0.0.0.0/0 reject\nhost all watchet_backup ::/0 reject"

func (o Options) configure(ctx context.Context, in *bufio.Reader, candidates []candidate, indices []int, opts flags, existingPassword string) ([]backup.Source, bool, int) {
	var completed []backup.Source
	var restart bool
	status := 0
	groups := make(map[string][]candidate)
	var order []string
	for _, index := range indices {
		item := candidates[index]
		if item.source.Type == "sqlite" {
			changed, err := o.sqliteAccess(ctx, item.source.Path, in, opts)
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
	for _, key := range order {
		items := groups[key]
		server := items[0].server
		sources := make([]backup.Source, 0, len(items))
		for _, item := range items {
			sources = append(sources, item.source)
		}
		finished, code := o.configureDatabase(ctx, server, sources, opts, existingPassword)
		status = max(status, code)
		completed = append(completed, finished...)
	}
	return completed, restart, status
}

func (o Options) configureDatabase(ctx context.Context, server databaseServer, sources []backup.Source, opts flags, existingPassword string) ([]backup.Source, int) {
	plan := o.planGrant(ctx, server, sources, opts)
	missingDatabase := slices.ContainsFunc(sources, func(source backup.Source) bool { return source.Database == "" })
	if plan.Unsafe {
		fmt.Fprintf(o.Out, "%s: %s\n", server.label(), backup.MaskOutput(plan.Issue, plan.Password, server.Env["MYSQL_ROOT_PASSWORD"], server.Env["MARIADB_ROOT_PASSWORD"]))
		if server.Kind == "postgres" {
			fmt.Fprintln(o.Out, "Put these lines first in pg_hba.conf and reload PostgreSQL")
			fmt.Fprintln(o.Out, rejectRules)
			fmt.Fprintln(o.Out, "SELECT pg_reload_conf();")
		}
		return nil, 3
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
		if _, err := o.query(ctx, server, "", plan.SQL); err != nil {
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
	}
	return sources, 0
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
	sql := strings.ReplaceAll(plan.SQL, "<password>", password)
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
			fmt.Fprintln(o.Out, rejectRules)
		}
		command := "sudo watchet-agent backup setup --existing-user watchet_backup --password-file <f>"
		if server.Manual {
			command += " --database <database>"
		}
		fmt.Fprintln(o.Out, command)
	}
}

func (o Options) sqliteAccess(ctx context.Context, path string, in *bufio.Reader, opts flags) (bool, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false, errors.New("SQLite database file is unavailable")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Gid == 0 {
		return false, errors.New("SQLite database belongs to group root")
	}
	groupID := strconv.FormatUint(uint64(stat.Gid), 10)
	group, err := user.LookupGroupId(groupID)
	if err != nil {
		return false, errors.New("SQLite database group is unavailable")
	}
	if privilegedGroup(group.Name) {
		// Joining a group such as shadow would give the agent far more than this database.
		return false, errors.New("SQLite database belongs to a privileged group")
	}
	fmt.Fprintf(o.Out, "Add watchet-agent to %s and grant group access to %s and its SQLite files\n", group.Name, path)
	if opts.dryRun {
		return false, nil
	}
	if !opts.yes {
		fmt.Fprintln(o.Out, "Apply these permissions? [y/N]")
		answer, err := scanAnswer(in)
		if err != nil || !strings.EqualFold(answer, "y") {
			return false, errors.New("SQLite permission changes declined")
		}
	}
	for _, file := range []struct {
		path string
		mode os.FileMode
	}{{path, 0o040}, {path + "-wal", 0o040}, {path + "-shm", 0o060}, {filepath.Dir(path), 0o050}} {
		if err := grantMode(file.path, file.mode); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, errors.New("cannot grant SQLite group permissions")
		}
	}
	// The membership comes last, so a refused grant never leaves the agent in the group.
	return o.sqliteGroup(ctx, group.Name, stat.Gid)
}

// privilegedGroups grant access beyond one application's files: secrets, raw disks, logs, root-equivalent
// tools. A web server group such as www-data is not among them.
var privilegedGroups = []string{
	"adm", "admin", "disk", "docker", "gshadow", "incus-admin", "kmem", "libvirt", "lxd", "mem", "shadow",
	"staff", "sudo", "sys", "systemd-journal", "tty", "utmp", "wheel",
}

func privilegedGroup(name string) bool { return slices.Contains(privilegedGroups, name) }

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

func grantMode(path string, mode os.FileMode) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(path)
	info, err := root.Stat(name)
	if err != nil {
		return err
	}
	return root.Chmod(name, info.Mode()|mode)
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
	private, err := os.MkdirTemp("/tmp", "watchet-setup-")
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
	env := append(o.localEnv(), plan.Env...)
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
	code, err := o.run(ctx, backup.LocalCommand{Argv: argv, Search: o.Search, Env: env, User: credential, Stdout: &size, Stderr: &diagnostics})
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
