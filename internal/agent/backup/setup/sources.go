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
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

type candidate struct {
	source backup.Source
	server databaseServer
}

var allowedContainer = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func (o Options) discover(ctx context.Context, laravel []string, existing []backup.Source) []candidate {
	servers, aliases := o.discoverServers(ctx)
	var candidates []candidate
	for _, server := range servers {
		query := postgresDatabases
		port := 5432
		if server.Kind == "mysql" {
			query, port = "SHOW DATABASES;", 3306
		}
		dbs, err := o.query(ctx, server, "", query)
		if err != nil {
			fmt.Fprintf(o.Out, "%s: cannot list databases using admin access\n", server.label())
			continue
		}
		for name := range strings.SplitSeq(dbs, "\n") {
			if !validDatabaseName(name) || systemDatabase(name) {
				continue
			}
			source := backup.Source{Type: server.Kind, Database: name, Docker: server.Container, Socket: server.Socket, Port: port, User: backupUser}
			candidates = append(candidates, candidate{source, server})
		}
	}
	for _, project := range laravelPaths(laravel, !o.TestMode) {
		value, err := readFile(filepath.Join(project, ".env"))
		if err != nil {
			continue
		}
		source, issue := applicationSource(parseEnv(bytes.NewReader(value)), project, aliases)
		if issue != "" {
			fmt.Fprintf(o.Out, "%s: %s\n", project, issue)
			continue
		}
		if source.Type == "" || source.Type != "sqlite" && !validDatabaseName(source.Database) {
			continue
		}
		server := databaseServer{Kind: source.Type}
		if current, ok := aliases[source.Type+"/"+source.Docker]; ok {
			server = current
		}
		if source.Docker == "" && source.Type != "sqlite" && source.Port != defaultPort(source.Type) {
			fmt.Fprintf(o.Out, "%s: admin access for port %d requires manual setup\n", project, source.Port)
			server.Socket = ""
		}
		candidates = append(candidates, candidate{source, server})
	}
	return nameCandidates(candidates, existing)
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
			server := databaseServer{Kind: kind, Container: container.Name, Env: make(map[string]string)}
			for _, variable := range config.Env {
				key, value, ok := strings.Cut(variable, "=")
				if ok && slices.Contains([]string{"POSTGRES_USER", "MYSQL_ROOT_PASSWORD", "MARIADB_ROOT_PASSWORD"}, key) {
					server.Env[key] = value
				}
			}
			result = append(result, server)
			aliases[container.Name] = server
			aliases[kind+"/"+container.Name] = server
			if service := config.Labels["com.docker.compose.service"]; service != "" {
				aliases[service] = server
			}
		}
	}
	for _, server := range []databaseServer{{Kind: "postgres", Socket: "/var/run/postgresql"}, {Kind: "mysql", Socket: "/var/run/mysqld/mysqld.sock"}} {
		path := server.Socket
		if server.Kind == "postgres" {
			path = filepath.Join(path, ".s.PGSQL.5432")
		}
		if info, err := os.Stat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
			aliases[server.Kind+"/"] = server
			result = append(result, server)
		}
	}
	return result, aliases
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
	return name != "" && len(name) <= 255 && !strings.HasPrefix(name, "-") && !strings.ContainsAny(name, "\x00\r\n\t")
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
		if slices.ContainsFunc(results, func(prior candidate) bool { return sameSource(prior.source, item.source) }) {
			continue
		}
		if i := slices.IndexFunc(existing, func(prior backup.Source) bool { return sameSource(prior, item.source) }); i >= 0 {
			item.source = existing[i]
		} else {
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

func sameSource(first, second backup.Source) bool {
	return first.Type == second.Type && first.Database == second.Database && first.Host == second.Host &&
		first.Socket == second.Socket && first.Docker == second.Docker && first.Path == second.Path && first.Port == second.Port
}
