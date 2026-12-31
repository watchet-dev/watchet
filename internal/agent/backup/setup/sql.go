package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

const (
	postgresDatabases = "SELECT datname FROM pg_database WHERE datallowconn ORDER BY datname;"
	// postgresHBA keeps the order of the view, which is the order PostgreSQL reads: line numbers start again in every
	// included file.
	postgresHBA = "SELECT COALESCE(json_agg(r), '[]') FROM (SELECT type,database,user_name,address,netmask,auth_method FROM pg_hba_file_rules WHERE error IS NULL) r;"
	postgresRLS = "SELECT n.nspname || '.' || c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE c.relrowsecurity ORDER BY 1 LIMIT 1;"
	// postgresLargeObjects counts the large objects the backup role may not read: pg_read_all_data leaves them out.
	postgresLargeObjects = "SELECT count(*) FROM pg_largeobject_metadata m WHERE NOT EXISTS (SELECT 1 FROM aclexplode(m.lomacl) a " +
		"WHERE a.privilege_type='SELECT' AND a.grantee IN (0, (SELECT oid FROM pg_roles WHERE rolname='watchet_backup')));"
	mysqlHosts = "SELECT Host FROM mysql.user WHERE User='watchet_backup';"
)

var errAdmin = errors.New("database admin access unavailable")

func (o Options) query(ctx context.Context, server databaseServer, database, sql string) (string, error) {
	var argv, env []string
	switch server.Kind {
	case "postgres":
		user := "postgres"
		if server.Env["POSTGRES_USER"] != "" {
			user = server.Env["POSTGRES_USER"]
		}
		if database == "" {
			database = "postgres"
		}
		argv = []string{"psql", "-X", "-Aqt", "-v", "ON_ERROR_STOP=1", "-U", user, "-d", "dbname=" + postgresConnString(database)}
		// A database's owner can put own functions and operators on its search path; none may run as the superuser.
		env = []string{"PGOPTIONS=-c search_path=pg_catalog"}
		if server.Container == "" {
			argv = append(argv, "-h", server.Socket, "-p", strconv.Itoa(server.port()))
		}
	case "mysql":
		user := "root"
		if password := firstNonEmpty(server.Env["MYSQL_ROOT_PASSWORD"], server.Env["MARIADB_ROOT_PASSWORD"]); password != "" {
			env = []string{"MYSQL_PWD=" + password}
		}
		argv = []string{"mariadb", "-NBr", "-u" + user}
		if server.Container == "" {
			argv = append(argv, "--socket="+server.Socket)
		}
	default:
		return "", errAdmin
	}
	stdout, code, err := o.sqlCommand(ctx, server, argv, env, sql)
	if server.Kind == "mysql" && (errors.Is(err, os.ErrNotExist) || code == 127) {
		argv[0] = "mysql"
		stdout, code, err = o.sqlCommand(ctx, server, argv, env, sql)
	}
	if err != nil || code != 0 {
		return "", errAdmin
	}
	return strings.TrimSpace(stdout), nil
}

func (o Options) sqlCommand(ctx context.Context, server databaseServer, argv, env []string, sql string) (string, int, error) {
	var out, diagnostics limitedOutput
	if server.Container != "" {
		code, err := o.Docker.Exec(ctx, server.Container, argv, env, strings.NewReader(sql+"\n"), &out, &diagnostics)
		if code != 0 && strings.Contains(diagnostics.String(), "executable file not found") {
			err = os.ErrNotExist
		}
		return out.String(), code, err
	}
	command := backup.LocalCommand{Argv: argv, Search: o.Search, Env: append(o.localEnv(), env...), Stdin: strings.NewReader(sql + "\n"), Stdout: &out}
	if server.Kind == "postgres" && !o.TestMode {
		var err error
		command.User, err = userCredentials("postgres")
		if err != nil {
			return "", -1, err
		}
	}
	code, err := o.run(ctx, command)
	return out.String(), code, err
}

type limitedOutput struct{ bytes.Buffer }

func (o *limitedOutput) Write(p []byte) (int, error) {
	if o.Len()+len(p) > 1<<20 {
		return 0, errors.New("database response is too large")
	}
	return o.Buffer.Write(p)
}

func postgresConnString(value string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value) + "'"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

type grantPlan struct {
	SQL, Password, Issue string
	Unsafe, Manual       bool
	// Lines are the pg_hba.conf lines that remove the issue of an unsafe plan.
	Lines string
	// Connect chooses between the socket and 127.0.0.1 for a new source of a PostgreSQL on the host; nil keeps them.
	Connect func(*backup.Source)
	// Notes are printed with the plan and do not stop it.
	Notes []string
}

const (
	socketRule = "local all watchet_backup scram-sha-256"
	socketNote = "%s in databases.yaml uses the socket, where PostgreSQL does not take the password of watchet_backup. Put this line first in pg_hba.conf and reload PostgreSQL, or remove the entry and run setup again:\n" + socketRule
)

const largeObjectsNote = `database %s has large objects that watchet_backup may not read, so its dump fails. Run this as the superuser in the database after setup, and again when the application stored new ones (docs/backups.md, "Large objects"):
DO $$ DECLARE o oid; BEGIN FOR o IN SELECT oid FROM pg_largeobject_metadata LOOP EXECUTE format('GRANT SELECT ON LARGE OBJECT %%s TO watchet_backup', o); END LOOP; END $$;`

func (o Options) planGrant(ctx context.Context, server databaseServer, selected []backup.Source, opts flags) grantPlan {
	var databases []string
	var tcp bool
	for _, source := range selected {
		name := firstNonEmpty(source.Database, "<database>")
		if !slices.Contains(databases, name) {
			databases = append(databases, name)
		}
		tcp = tcp || source.Host != ""
	}
	if server.Manual {
		plan := grantPlan{Password: "<password>", Issue: errAdmin.Error(), Manual: true}
		if server.Kind == "postgres" {
			plan.SQL = postgresGrant(databases, false, false, opts.rotate, plan.Password)
		} else {
			if slices.Contains(databases, "<database>") {
				plan.SQL = "-- Database: <database>\n"
			}
			plan.SQL += mysqlGrant(server.Maria, tcp, true, plan.Password)
		}
		return plan
	}
	if server.Kind == "postgres" {
		return o.planPostgres(ctx, server, databases, selected, opts)
	}
	return o.planMySQL(ctx, server, tcp, opts)
}

func (o Options) planPostgres(ctx context.Context, server databaseServer, databases []string, selected []backup.Source, opts flags) grantPlan {
	manual := grantPlan{Password: "<password>", Issue: errAdmin.Error(), Manual: true}
	version, err := o.query(ctx, server, "", "SHOW server_version_num;")
	var bypass bool
	var rlsTable string
	var notes []string
	for _, database := range databases {
		table, _ := o.query(ctx, server, database, postgresRLS)
		if table != "" {
			bypass = true
			rlsTable = table
		}
		if count, err := o.query(ctx, server, database, postgresLargeObjects); err == nil && count != "" && count != "0" {
			notes = append(notes, fmt.Sprintf(largeObjectsNote, database))
		}
	}
	manual.SQL = postgresGrant(databases, bypass, false, opts.rotate, manual.Password)
	if err != nil || !supportedDatabase("postgres", version) {
		return manual
	}
	value, err := o.query(ctx, server, "", postgresHBA)
	var hba []hbaRule
	if err != nil || json.Unmarshal([]byte(value), &hba) != nil {
		return manual
	}
	trust := server.Container != "" && localTrust(hba, databases)
	role, err := o.query(ctx, server, "", "SELECT CASE WHEN rolpassword IS NULL THEN 'trust' ELSE 'password' END FROM pg_authid WHERE rolname='watchet_backup';")
	if err != nil {
		return manual
	}
	password := ""
	if unsafeHBA(hba, databases, !trust || role == "password") {
		return grantPlan{Issue: "pg_hba.conf permits remote backup access", Unsafe: true, Lines: rejectLines(server)}
	}
	var connect func(*backup.Source)
	if server.Container == "" {
		if connect, err = o.planConnection(ctx, server, hba, databases, selected, opts); err != nil {
			return grantPlan{Issue: err.Error(), Unsafe: true, Lines: socketRule}
		}
		for _, source := range selected {
			if source.Socket != "" && source.User == backupUser && listed(opts.previous, source.Name) && !passwordOnSocket(hba, databases) {
				notes = append(notes, fmt.Sprintf(socketNote, source.Name))
			}
		}
	}
	if !trust {
		password, err = o.databasePassword(server, opts.rotate, role != "")
		if err != nil {
			manual.Issue = err.Error()
			return manual
		}
	}
	if opts.dryRun && password != "" {
		password = "<password>"
	}
	plan := grantPlan{SQL: postgresGrant(databases, bypass, role != "", opts.rotate, password), Password: password, Connect: connect, Notes: notes}
	if bypass {
		plan.Issue = fmt.Sprintf("table %s has row-level security; grant BYPASSRLS to watchet_backup", rlsTable)
	}
	return plan
}

func (o Options) planMySQL(ctx context.Context, server databaseServer, tcp bool, opts flags) grantPlan {
	version, err := o.query(ctx, server, "", "SELECT VERSION();")
	// The server's own VERSION() decides; without it, the image name. Env vars do not: shared compose
	// files set MARIADB_ROOT_PASSWORD on MySQL images too, and MySQL rejects MariaDB's privilege names.
	// The manual SQL always sets the password: the operator applies it together with the file setup saves,
	// and a user created earlier would otherwise keep a password nobody has.
	maria := server.Maria
	if err == nil {
		maria = strings.Contains(strings.ToLower(version), "mariadb")
	}
	manual := grantPlan{SQL: mysqlGrant(maria, tcp, true, "<password>"), Issue: errAdmin.Error(), Password: "<password>", Manual: true}
	if err != nil || !supportedDatabase("mysql", version) {
		return manual
	}
	hosts, err := o.query(ctx, server, "", mysqlHosts)
	if err != nil {
		return manual
	}
	if err := checkMySQLHosts(hosts); err != nil {
		return grantPlan{Issue: err.Error(), Unsafe: true}
	}
	password, err := o.databasePassword(server, opts.rotate, hosts != "")
	if err != nil {
		manual.Issue = err.Error()
		return manual
	}
	if opts.dryRun {
		password = "<password>"
	}
	return grantPlan{SQL: mysqlGrant(maria, tcp, opts.rotate, password), Password: password}
}
