// Package backup reads database source definitions and runs agent backup tasks.
package backup

import (
	"bufio"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const DefaultEtcDir = "/etc/watchet-agent"

var (
	sourceName    = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)
	containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	fieldName     = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

type Source struct {
	Name, Type, Database, Host, Socket, Docker, User, PasswordFile, Path string
	Port                                                                 int
	Tool, ToolVersion, Error                                             string
	// probeFailed is set when Error is the outcome of the last tool check, which the next run repeats (S5-CONF-4).
	probeFailed bool
}

// ParseSources returns parsed sources and any file-level syntax error. The
// caller must reject every source when a file-level error is present.
func ParseSources(input io.Reader, secrets string) ([]Source, error) {
	if secrets == "" {
		secrets = filepath.Join(DefaultEtcDir, "secrets")
	}
	var items []map[string]string
	var current map[string]string
	var parseErr error
	var topLevel bool
	invalidLine := func(line int, message string) {
		if parseErr == nil {
			parseErr = fmt.Errorf("line %d: %s", line, message)
		}
	}
	indent := -1
	scanner := bufio.NewScanner(input)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		if strings.ContainsRune(line, '\t') || !utf8.ValidString(line) {
			invalidLine(lineNo, "expected UTF-8 and spaces")
			continue
		}
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !topLevel {
			if line != trimmed || sourceComment(trimmed) != "sources:" {
				invalidLine(lineNo, "expected the sources key")
				continue
			}
			topLevel = true
			continue
		}
		spaces := len(line) - len(trimmed)
		if strings.HasPrefix(trimmed, "- ") && spaces > 0 && (indent == -1 || spaces == indent) {
			indent = spaces
			trimmed = trimmed[2:]
			current = map[string]string{}
			items = append(items, current)
		} else if current == nil || spaces != indent+2 {
			invalidLine(lineNo, "invalid source indentation or key")
			continue
		}
		key, raw, ok := strings.Cut(trimmed, ":")
		if !ok || !fieldName.MatchString(key) || (raw != "" && raw[0] != ' ') {
			invalidLine(lineNo, "expected a scalar source field")
			continue
		}
		value, ok := sourceScalar(strings.TrimLeft(raw, " "))
		if _, duplicate := current[key]; duplicate || !ok {
			invalidLine(lineNo, "invalid or duplicate source field")
			continue
		}
		current[key] = value
	}
	if parseErr == nil {
		if err := scanner.Err(); err != nil {
			parseErr = fmt.Errorf("line %d: cannot read source line: %w", lineNo+1, err)
		} else if !topLevel {
			parseErr = fmt.Errorf("line 1: expected the sources key")
		}
	}
	sources := make([]Source, 0, len(items))
	names := make(map[string]int)
	for _, fields := range items {
		s := validateSource(fields, secrets)
		names[s.Name]++
		sources = append(sources, s)
	}
	for i := range sources {
		if names[sources[i].Name] > 1 {
			sources[i].Error = "name is already used"
		}
	}
	return sources, parseErr
}

func sourceComment(value string) string {
	if strings.HasPrefix(value, "#") {
		return ""
	}
	value, _, _ = strings.Cut(value, " #")
	return strings.TrimRight(value, " ")
}

func sourceScalar(input string) (string, bool) {
	if input == "" {
		return "", true
	}
	quote := input[0]
	if quote != '\'' && quote != '"' {
		plain := sourceComment(input)
		if plain != "" && (strings.ContainsRune("&*[{]}|>!%@`", rune(plain[0])) || strings.Contains(plain, ": ") || strings.HasSuffix(plain, ":")) {
			return "", false
		}
		return plain, true
	}
	var value strings.Builder
	for i := 1; i < len(input); i++ {
		current := input[i]
		if quote == '"' && current == '\\' {
			i++
			if i >= len(input) || (input[i] != '"' && input[i] != '\\') {
				return "", false
			}
			value.WriteByte(input[i])
			continue
		}
		if current == quote {
			if quote == '\'' && i+1 < len(input) && input[i+1] == '\'' {
				i++
				value.WriteByte(quote)
				continue
			}
			rest := input[i+1:]
			return value.String(), rest == "" || (rest[0] == ' ' && sourceComment(strings.TrimLeft(rest, " ")) == "")
		}
		value.WriteByte(current)
	}
	return "", false
}

func validateSource(fields map[string]string, secrets string) Source {
	s := Source{
		Name: fields["name"], Type: fields["type"], Database: fields["database"], Host: fields["host"],
		Socket: fields["socket"], Docker: fields["docker"], User: fields["user"], PasswordFile: fields["password_file"], Path: fields["path"],
	}
	s.Error = s.validationError(fields, secrets)
	return s
}

func (s *Source) validationError(fields map[string]string, secrets string) string {
	if !sourceName.MatchString(s.Name) {
		return "invalid name"
	}
	switch s.Type {
	case "postgres", "mysql":
		for key := range fields {
			switch key {
			case "name", "type", "database", "host", "socket", "docker", "port", "user", "password_file":
			default:
				return "unknown database source field"
			}
		}
	case "sqlite":
		for key := range fields {
			if key != "name" && key != "type" && key != "path" {
				return "unknown sqlite source field"
			}
		}
		if !filepath.IsAbs(s.Path) || hasControl(s.Path) {
			return "path must be absolute"
		}
		return ""
	default:
		return "invalid type"
	}
	if s.Database == "" || len(s.Database) > 255 || strings.HasPrefix(s.Database, "-") || hasControl(s.Database) {
		return "invalid database"
	}
	count := 0
	for _, key := range []string{"host", "socket", "docker"} {
		if _, ok := fields[key]; ok {
			count++
			if fields[key] == "" {
				return "empty connection field"
			}
		}
	}
	if count != 1 {
		return "exactly one of host, socket or docker is required"
	}
	if s.Host != "" && s.Host != "127.0.0.1" && s.Host != "::1" && s.Host != "localhost" {
		return "host must be local"
	}
	if s.Socket != "" && (!filepath.IsAbs(s.Socket) || hasControl(s.Socket)) {
		return "socket must be absolute"
	}
	if s.Docker != "" && !containerName.MatchString(s.Docker) {
		return "invalid docker container name"
	}
	s.Port = 5432
	if s.Type == "mysql" {
		s.Port = 3306
	}
	if port, ok := fields["port"]; ok {
		value, err := strconv.Atoi(port)
		canSetPort := s.Host != "" || s.Type == "postgres" && s.Socket != ""
		if !canSetPort || err != nil || value < 1 || value > 65535 {
			return "invalid port"
		}
		s.Port = value
	}
	if s.User == "" {
		s.User = "watchet_backup"
	}
	if hasControl(s.User) {
		return "invalid user"
	}
	if s.PasswordFile == "" && s.Type == "postgres" && s.Docker != "" {
		return ""
	}
	if !filepath.IsAbs(s.PasswordFile) || !strings.HasPrefix(filepath.Clean(s.PasswordFile), filepath.Clean(secrets)+string(filepath.Separator)) || hasControl(s.PasswordFile) {
		return "password_file must be under the secrets directory"
	}
	return ""
}

func hasControl(value string) bool { return strings.ContainsFunc(value, unicode.IsControl) }
