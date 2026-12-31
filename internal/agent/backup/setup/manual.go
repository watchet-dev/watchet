package setup

import (
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

// grantInside is where the prepared SQL is copied inside a MySQL container, so the client there can
// read it while prompting for the root password on the terminal.
const grantInside = "/tmp/watchet-grant.sql"

// manualSteps turns a manual grant plan into commands the operator pastes one by one, unchanged.
// Every explanation is a shell comment above its single command, so the text stays pasteable.
// The SQL, with the real password, waits in sqlPath beside the password file; the agent cannot run it
// because it lacks the database admin's credentials, which the commands ask for interactively instead.
func manualSteps(server databaseServer, sources []backup.Source, sqlPath, passwordPath string) string {
	type step struct{ note, command string }
	var steps []step
	switch {
	case server.Kind == "mysql" && server.Container != "":
		client := "mysql"
		if server.Maria {
			client = "mariadb"
		}
		container := shellQuote(server.Container)
		steps = append(steps,
			step{"Only if you do not know the root password: a random one is in the container log", "sudo docker logs " + container + " 2>&1 | grep 'GENERATED ROOT PASSWORD'"},
			step{"Copy the prepared SQL into the container", "sudo docker cp " + shellQuote(sqlPath) + " " + shellQuote(server.Container+":"+grantInside)},
			step{"Create the backup user, entering the root password when asked", "sudo docker exec -it " + container + " sh -c " + shellQuote(client+" -uroot -p < "+grantInside+" && rm "+grantInside)},
		)
	case server.Kind == "mysql" && server.Socket == "":
		// Without a host the client would use the default socket, which belongs to another server.
		port := strconv.Itoa(server.port())
		steps = append(steps, step{
			"Create the backup user. Only for another MySQL server that you run on port " + port +
				" yourself, not for one listed above: the command sends its root password there",
			"sudo sh -c " + shellQuote("mysql -h 127.0.0.1 -P "+port+" -uroot -p < "+shellQuote(sqlPath)),
		})
	case server.Kind == "mysql":
		steps = append(steps, step{"Create the backup user", "sudo sh -c " + shellQuote("mysql --socket="+shellQuote(server.Socket)+" < "+shellQuote(sqlPath))})
	default:
		note := "Put these lines first in pg_hba.conf, then reload PostgreSQL:\n#   " + strings.ReplaceAll(rejectLines(server), "\n", "\n#   ")
		steps = append(steps, step{note, ""})
		// A server found only through a Laravel project has no socket; its host from the project is used then.
		host := server.Socket
		for _, source := range sources {
			host = firstNonEmpty(host, source.Host)
		}
		if host != "" {
			host = " -h " + shellQuote(host)
		}
		command := "sudo -u postgres psql -X -v ON_ERROR_STOP=1" + host + " -p " + strconv.Itoa(server.port()) + " -d postgres < " + shellQuote(sqlPath)
		if server.Container != "" {
			user := firstNonEmpty(server.Env["POSTGRES_USER"], "postgres")
			command = "docker exec -i " + shellQuote(server.Container) + " psql -X -v ON_ERROR_STOP=1 -U " + shellQuote(user) + " -d postgres < " + shellQuote(sqlPath)
		}
		steps = append(steps, step{"Create the backup user", "sudo sh -c " + shellQuote(command)})
	}
	finish := step{"Finish the setup", "sudo watchet-agent backup setup --existing-user " + backupUser + " --password-file " + shellQuote(passwordPath)}
	if server.Manual {
		// The agent could not list this server's databases, so the rerun names them.
		for _, source := range sources {
			name := source.Database
			if name == "" {
				name = "DATABASE_NAME"
				finish.note = "Finish the setup, with the database name in place of DATABASE_NAME"
			}
			finish.command += " --database " + shellQuote(name)
		}
	}
	steps = append(steps, finish)

	var out strings.Builder
	out.WriteString("\nRun these commands on this server, one at a time:\n")
	for i, s := range steps {
		out.WriteString("\n# " + strconv.Itoa(i+1) + ". " + s.note + "\n")
		if s.command != "" {
			out.WriteString(s.command + "\n")
		}
	}
	return out.String()
}

// shellQuote returns value as one shell word: as it is when it holds only characters the shell leaves alone,
// otherwise in single quotes, with each single quote inside closed, escaped and reopened.
func shellQuote(value string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("@%+=:,./_-", r)
	}
	if value != "" && !strings.ContainsFunc(value, func(r rune) bool { return !plain(r) }) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
