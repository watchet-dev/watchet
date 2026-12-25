package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

type databaseServer struct {
	Kind, Container, Socket string
	Env                     map[string]string
	Port                    int
	Manual, Maria           bool
	// Beside is a server on the default port next to the one behind the MySQL socket, which has another port or none.
	Beside bool
}

func imageName(image string) string {
	name, _, _ := strings.Cut(path.Base(image), "@")
	name, _, _ = strings.Cut(name, ":")
	return name
}

func imageKind(image string) string {
	switch name := imageName(image); name {
	case "postgres":
		return "postgres"
	case "mysql", "mariadb":
		return "mysql"
	default:
		return ""
	}
}

func parseEnv(input io.Reader) map[string]string {
	values := make(map[string]string)
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" || strings.HasPrefix(key, "#") {
			continue
		}
		value, ok = envValue(strings.TrimSpace(value))
		if ok && !strings.Contains(value, "${") {
			values[strings.TrimSpace(key)] = value
		}
	}
	return values
}

func envValue(value string) (string, bool) {
	if value == "" || value[0] != '\'' && value[0] != '"' {
		plain, _, _ := strings.Cut(value, " #")
		return strings.TrimRight(plain, " \t"), true
	}
	quote := value[0]
	var result strings.Builder
	for i := 1; i < len(value); i++ {
		if value[i] == quote {
			trailing := strings.TrimSpace(value[i+1:])
			return result.String(), trailing == "" || strings.HasPrefix(trailing, "#")
		}
		if quote == '"' && value[i] == '\\' && i+1 < len(value) && (value[i+1] == '\\' || value[i+1] == '"') {
			i++
		}
		_ = result.WriteByte(value[i])
	}
	return "", false
}

func systemDatabase(db string) bool {
	return strings.HasPrefix(db, "template") || slices.Contains([]string{"postgres", "mysql", "sys", "information_schema", "performance_schema"}, db)
}

func applicationSource(values map[string]string, project string, containers map[string]databaseServer) (backup.Source, string) {
	s := backup.Source{Database: values["DB_DATABASE"], User: "watchet_backup"}
	switch values["DB_CONNECTION"] {
	case "sqlite":
		s.Type, s.Path = "sqlite", s.Database
		s.Database, s.User = "", ""
		if s.Path == "" {
			s.Path = "database/database.sqlite"
		}
		if !filepath.IsAbs(s.Path) {
			s.Path = filepath.Join(project, s.Path)
		}
		return s, ""
	case "pgsql":
		s.Type, s.Port = "postgres", 5432
	case "mysql", "mariadb":
		s.Type, s.Port = "mysql", 3306
	default:
		return backup.Source{}, ""
	}
	if s.Database == "" || systemDatabase(s.Database) {
		return backup.Source{}, ""
	}
	host := values["DB_HOST"]
	switch host {
	case "127.0.0.1", "::1", "localhost":
		s.Host = host
		if value := values["DB_PORT"]; value != "" {
			port, err := strconv.Atoi(value)
			if err != nil || port < 1 || port > 65535 {
				return backup.Source{}, "invalid database port"
			}
			s.Port = port
		}
	default:
		if server, ok := containers[host]; ok && server.Kind == s.Type {
			s.Docker = server.Container
		} else {
			return backup.Source{}, "remote database hosts are not supported"
		}
	}
	return s, ""
}

func uniqueName(name string, used map[string]bool) string {
	name = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, strings.ToLower(name))
	if name == "" {
		name = "database"
	}
	base := name[:min(40, len(name))]
	name = base
	for i := 2; used[name]; i++ {
		suffix := "-" + strconv.Itoa(i)
		name = base[:min(len(base), 40-len(suffix))] + suffix
	}
	used[name] = true
	return name
}

func choose(input io.Reader, count int, terminal, yes bool) ([]int, error) {
	if yes {
		indices := make([]int, count)
		for i := range indices {
			indices[i] = i
		}
		return indices, nil
	}
	if !terminal {
		return nil, errors.New("use --yes")
	}
	line, err := scanAnswer(input)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(line) {
	case "all":
		return choose(input, count, terminal, true)
	case "none":
		return nil, nil
	}
	var chosen []int
	for part := range strings.SplitSeq(line, ",") {
		number, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || number < 1 || number > count {
			return nil, fmt.Errorf("invalid database selection")
		}
		if !slices.Contains(chosen, number-1) {
			chosen = append(chosen, number-1)
		}
	}
	return chosen, nil
}

func scanAnswer(input io.Reader) (string, error) {
	reader, ok := input.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(input)
	}
	line, err := reader.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		return "", err
	}
	return strings.TrimSpace(line), nil
}
