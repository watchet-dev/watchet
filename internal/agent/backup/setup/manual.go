package setup

import (
	"fmt"
	"strconv"
	"strings"
)

// manualSteps turns a manual grant plan into numbered commands the operator pastes as they are.
// The SQL, with the real password, waits in sqlPath beside the password file; the agent cannot run it because it
// lacks the database admin's credentials, which the commands ask for interactively instead.
func manualSteps(server databaseServer, sqlPath, passwordPath string) string {
	var steps []string
	if server.Kind == "postgres" {
		steps = append(steps, "Put these lines first in pg_hba.conf, then reload PostgreSQL:\n"+indent(rejectRules))
	}
	steps = append(steps, "Create the backup user (asks for the database admin password if one is needed):\n"+indent(grantCommand(server, sqlPath)+" && sudo rm "+sqlPath))
	if server.Kind == "mysql" && server.Container != "" {
		steps[len(steps)-1] += "\n   The admin password is the container's MYSQL_ROOT_PASSWORD. A random one is in its log:\n" +
			indent("sudo docker logs "+server.Container+" 2>&1 | grep 'GENERATED ROOT PASSWORD'")
	}
	finish := "sudo watchet-agent backup setup --existing-user " + backupUser + " --password-file " + passwordPath
	if server.Manual {
		finish += " --database <database>"
		steps = append(steps, "Finish the setup, with the database name in place of <database>:\n"+indent(finish))
	} else {
		steps = append(steps, "Finish the setup:\n"+indent(finish))
	}
	var out strings.Builder
	out.WriteString("Set up access for " + server.label() + " by hand, running these commands in order:\n")
	for i, step := range steps {
		fmt.Fprintf(&out, "%d. %s\n", i+1, step)
	}
	return out.String()
}

func grantCommand(server databaseServer, sqlPath string) string {
	const inside = "/tmp/watchet-grant.sql"
	switch {
	case server.Kind == "mysql" && server.Container != "":
		client := "mysql"
		if server.Maria {
			client = "mariadb"
		}
		// The client prompts on the container's terminal while reading the SQL from a file there.
		return "sudo docker cp " + sqlPath + " " + server.Container + ":" + inside + " && sudo docker exec -it " + server.Container +
			" sh -c '" + client + " -uroot -p < " + inside + "; s=$?; rm -f " + inside + "; exit $s'"
	case server.Kind == "mysql":
		return "sudo sh -c 'mysql --socket=" + server.Socket + " < " + sqlPath + "'"
	case server.Container != "":
		user := firstNonEmpty(server.Env["POSTGRES_USER"], "postgres")
		return "sudo sh -c 'docker exec -i " + server.Container + " psql -X -v ON_ERROR_STOP=1 -U " + user + " -d postgres < " + sqlPath + "'"
	default:
		return "sudo sh -c 'sudo -u postgres psql -X -v ON_ERROR_STOP=1 -h " + server.Socket + " -p " + strconv.Itoa(server.port()) + " -d postgres < " + sqlPath + "'"
	}
}

func indent(text string) string {
	return "   " + strings.ReplaceAll(text, "\n", "\n   ")
}
