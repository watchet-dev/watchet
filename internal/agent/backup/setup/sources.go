package setup

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

type candidate struct {
	source backup.Source
	server databaseServer
	// project and relative hold, for a SQLite candidate, the project directory and the database path inside it
	// as discovery resolved them; setup checks them again before it changes any permission.
	project, relative string
}

var allowedContainer = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func (o Options) discover(ctx context.Context, opts flags, existing []backup.Source) []candidate {
	servers, aliases := o.discoverServers(ctx)
	var candidates []candidate
	manual := make(map[string]bool)
	for _, server := range servers {
		query := postgresDatabases
		if server.Kind == "mysql" {
			query = "SHOW DATABASES;"
		}
		dbs, err := o.query(ctx, server, "", query)
		names := strings.Split(dbs, "\n")
		if err != nil {
			server.Manual = true
			manual[server.key()] = true
			names = opts.databases
			if len(names) == 0 {
				// Without admin access the list is unavailable; the database the image created is still known.
				names = []string{firstNonEmpty(server.Env["MYSQL_DATABASE"], server.Env["MARIADB_DATABASE"], server.Env["POSTGRES_DB"])}
			}
		}
		for _, name := range names {
			if !printable(name) {
				fmt.Fprintf(o.Out, "%s: skipped a database whose name has non-printable characters\n", server.label())
				continue
			}
			if (name != "" || !server.Manual) && (!validDatabaseName(name) || systemDatabase(name)) {
				continue
			}
			source := backup.Source{Type: server.Kind, Database: name, Docker: server.Container, Socket: server.Socket, Port: server.port(), User: backupUser}
			candidates = append(candidates, candidate{source: source, server: server})
		}
	}
	for _, project := range laravelPaths(opts.laravel, !o.TestMode) {
		value, err := readFile(filepath.Join(project, ".env"))
		if err != nil {
			continue
		}
		source, issue := applicationSource(parseEnv(bytes.NewReader(value)), project, aliases)
		var root, relative string
		if issue == "" && (!printable(project) || !printable(source.Database) || !printable(source.Path)) {
			issue = "skipped, the database name or path has non-printable characters"
		} else if issue == "" && source.Type == "sqlite" {
			root, relative, issue = resolveSQLite(project, source.Path)
		}
		if issue != "" {
			fmt.Fprintf(o.Out, "%s: %s\n", shown(project), issue)
			continue
		}
		if source.Type == "" || source.Type != "sqlite" && !validDatabaseName(source.Database) {
			continue
		}
		server := databaseServer{Kind: source.Type, Port: source.Port}
		current, ok := aliases[applicationServerKey(source)]
		if !ok && source.Type == "mysql" && source.Host == "localhost" {
			// MySQL clients take the socket for this host, so the project uses the server behind it.
			current, ok = aliases["mysql/socket"]
		}
		if ok {
			server = current
			server.Manual = manual[server.key()]
		} else if source.Docker == "" && source.Type != "sqlite" {
			server.Manual = true
			server.Beside = slices.ContainsFunc(servers, func(other databaseServer) bool { return other.key() == server.key() })
		}
		candidates = append(candidates, candidate{source: source, server: server, project: root, relative: relative})
	}
	known := make(map[string]bool)
	for _, item := range candidates {
		if item.source.Database != "" {
			known[applicationServerKey(item.source)] = true
		}
	}
	candidates = slices.DeleteFunc(candidates, func(item candidate) bool {
		return item.server.Manual && item.source.Database == "" && known[applicationServerKey(item.source)]
	})
	return nameCandidates(candidates, existing)
}

func applicationServerKey(source backup.Source) string {
	if source.Docker != "" {
		return source.Type + "/" + source.Docker
	}
	return source.Type + "/" + strconv.Itoa(source.Port)
}

func (o Options) discoverServers(ctx context.Context) ([]databaseServer, map[string]databaseServer) {
	var result []databaseServer
	aliases := make(map[string]databaseServer)
	if o.Docker != nil {
		containers, _ := o.Docker.RunningContainers(ctx)
		for _, container := range containers {
			kind := imageKind(container.Image)
			if kind == "" || !allowedContainer.MatchString(container.Name) {
				continue
			}
			config, _ := o.Docker.InspectConfig(ctx, container.Name)
			server := databaseServer{Kind: kind, Container: container.Name, Maria: imageName(container.Image) == "mariadb", Env: make(map[string]string)}
			for _, variable := range config.Env {
				key, value, ok := strings.Cut(variable, "=")
				if ok && slices.Contains([]string{"POSTGRES_USER", "POSTGRES_DB", "MYSQL_ROOT_PASSWORD", "MARIADB_ROOT_PASSWORD", "MYSQL_DATABASE", "MARIADB_DATABASE"}, key) {
					server.Env[key] = value
				}
			}
			if !printable(server.Env["POSTGRES_USER"]) {
				fmt.Fprintf(o.Out, "%s: skipped, POSTGRES_USER has non-printable characters\n", container.Name)
				continue
			}
			result = append(result, server)
			aliases[container.Name] = server
			aliases[kind+"/"+container.Name] = server
			if service := config.Labels["com.docker.compose.service"]; service != "" {
				aliases[service] = server
			}
		}
	}
	for _, server := range postgresSocketServers("/var/run/postgresql") {
		aliases["postgres/"+strconv.Itoa(server.Port)] = server
		result = append(result, server)
	}
	mysql := databaseServer{Kind: "mysql", Socket: "/var/run/mysqld/mysqld.sock"}
	if info, err := os.Stat(mysql.Socket); err == nil && info.Mode()&os.ModeSocket != 0 {
		// The server itself names its port, so a project that uses another one is not taken for this server. Port 0 means
		// that it has none (skip_networking): whatever listens on 3306 is then not this server.
		port := "3306"
		if value, err := o.query(ctx, mysql, "", "SELECT @@port;"); err == nil && value != "" {
			port = value
		}
		aliases["mysql/"+port], aliases["mysql/socket"] = mysql, mysql
		result = append(result, mysql)
	}
	return result, aliases
}

func postgresSocketServers(dir string) []databaseServer {
	entries, _ := os.ReadDir(dir)
	var result []databaseServer
	for _, entry := range entries {
		suffix, matches := strings.CutPrefix(entry.Name(), ".s.PGSQL.")
		if !matches || entry.Type()&os.ModeSocket == 0 {
			continue
		}
		port, err := strconv.Atoi(suffix)
		if err == nil && port > 0 && port <= 65535 && strconv.Itoa(port) == suffix {
			result = append(result, databaseServer{Kind: "postgres", Socket: dir, Port: port})
		}
	}
	return result
}

func laravelPaths(explicit []string, includeSystem bool) []string {
	set := make(map[string]bool)
	var paths []string
	add := func(path string) {
		absolute, err := filepath.Abs(path)
		if err == nil && !set[absolute] {
			set[absolute] = true
			paths = append(paths, absolute)
		}
	}
	for _, path := range explicit {
		add(path)
	}
	if !includeSystem {
		return paths
	}
	for _, root := range []string{"/srv", "/var/www"} {
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			relative, _ := filepath.Rel(root, path)
			if entry.IsDir() && strings.Count(relative, string(filepath.Separator)) >= 3 {
				return filepath.SkipDir
			}
			if entry.Type().IsRegular() && entry.Name() == ".env" {
				add(filepath.Dir(path))
			}
			return nil
		})
	}
	return paths
}

func validDatabaseName(name string) bool {
	return name != "" && len(name) <= 255 && !strings.HasPrefix(name, "-") && printable(name)
}

// printable reports whether text can reach the operator's terminal and a printed command as it is:
// valid UTF-8 without control characters such as ESC, which would drive the terminal.
func printable(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

// shown quotes text for a note when it is not printable as it is.
func shown(text string) string {
	if printable(text) {
		return text
	}
	return strconv.QuoteToASCII(text)
}

// resolveSQLite keeps a SQLite file named by a project's dotenv inside that project, symlinks resolved, so the
// file cannot point setup's group and permission changes at a file elsewhere on the host. It returns the resolved
// project directory and the file's path inside it, or an issue for the operator.
func resolveSQLite(project, path string) (string, string, string) {
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", "", "SQLite database file is unavailable"
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", "SQLite database file is unavailable"
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relative) {
		return "", "", "skipped, the SQLite database is outside the project"
	}
	return root, relative, ""
}

func defaultPort(kind string) int {
	if kind == "postgres" {
		return 5432
	}
	return 3306
}

func nameCandidates(candidates []candidate, existing []backup.Source) []candidate {
	used := make(map[string]bool)
	for _, source := range existing {
		used[source.Name] = true
	}
	var results []candidate
	for _, item := range candidates {
		i := slices.IndexFunc(existing, func(prior backup.Source) bool { return sameSource(prior, item.source) })
		if i < 0 {
			i = slices.IndexFunc(existing, func(prior backup.Source) bool { return sameHostDatabase(prior, item.source) })
		}
		if i >= 0 {
			item.source = existing[i]
		}
		if j := slices.IndexFunc(results, func(prior candidate) bool {
			return sameSource(prior.source, item.source) || i < 0 && sameHostDatabase(prior.source, item.source)
		}); j >= 0 {
			if i < 0 && item.source.Host != "" {
				// The connection of the project is known to work, the socket may not take a password (S5-SET-17).
				results[j].source.Host, results[j].source.Socket = item.source.Host, item.source.Socket
			}
			continue
		}
		if i < 0 {
			name := item.source.Database
			if item.source.Type == "sqlite" {
				name = filepath.Base(item.source.Path)
				name = strings.TrimSuffix(name, filepath.Ext(name))
			}
			item.source.Name = uniqueName(name, used)
		}
		results = append(results, item)
	}
	return results
}

// sameHostDatabase reports whether two sources are one PostgreSQL database of this host, found on the socket and, in an
// entry or a project, on the loopback address (S5-SET-17).
func sameHostDatabase(first, second backup.Source) bool {
	local := func(source backup.Source) bool {
		return source.Type == "postgres" && source.Docker == "" && (source.Host == "" || backup.IsLoopback(source.Host))
	}
	return local(first) && local(second) && first.Database == second.Database && first.Port == second.Port &&
		(first.Host != "" || second.Host != "")
}

func sameSource(first, second backup.Source) bool {
	return first.Type == second.Type && first.Database == second.Database && first.Host == second.Host &&
		first.Socket == second.Socket && first.Docker == second.Docker && first.Path == second.Path && first.Port == second.Port
}
