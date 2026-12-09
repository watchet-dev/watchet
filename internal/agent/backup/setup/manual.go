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
		steps = append(steps,
			step{"Only if you do not know the root password: a random one is in the container log", "sudo docker logs " + server.Container + " 2>&1 | grep 'GENERATED ROOT PASSWORD'"},
			step{"Copy the prepared SQL into the container", "sudo docker cp " + sqlPath + " " + server.Container + ":" + grantInside},
			step{"Create the backup user, entering the root password when asked", "sudo docker exec -it " + server.Container + " sh -c '" + client + " -uroot -p < " + grantInside + " && rm " + grantInside + "'"},
		)
	case server.Kind == "mysql":
		steps = append(steps, step{"Create the backup user", "sudo sh -c 'mysql --socket=" + server.Socket + " < " + sqlPath + "'"})
	default:
		note := "Put these lines first in pg_hba.conf, then reload PostgreSQL:\n#   " + strings.ReplaceAll(rejectRules, "\n", "\n#   ")
		steps = append(steps, step{note, ""})
		command := "sudo sh -c 'sudo -u postgres psql -X -v ON_ERROR_STOP=1 -h " + server.Socket + " -p " + strconv.Itoa(server.port()) + " -d postgres < " + sqlPath + "'"
		if server.Container != "" {
			user := firstNonEmpty(server.Env["POSTGRES_USER"], "postgres")
			command = "sudo sh -c 'docker exec -i " + server.Container + " psql -X -v ON_ERROR_STOP=1 -U " + user + " -d postgres < " + sqlPath + "'"
		}
		steps = append(steps, step{"Create the backup user", command})
	}
	finish := step{"Finish the setup", "sudo watchet-agent backup setup --existing-user " + backupUser + " --password-file " + passwordPath}
	if server.Manual {
		// The agent could not list this server's databases, so the rerun names them.
		for _, source := range sources {
			name := source.Database
			if name == "" {
				name = "DATABASE_NAME"
				finish.note = "Finish the setup, with the database name in place of DATABASE_NAME"
			}
			finish.command += " --database " + name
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
