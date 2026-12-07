package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

type AgentStatus struct {
	ResticVersion string           `json:"restic_version"`
	Repo          RepositoryStatus `json:"repo"`
	Sources       []SourceStatus   `json:"sources"`
}

type RepositoryStatus struct {
	Initialized         bool   `json:"initialized"`
	PasswordConfirmedAt *int64 `json:"password_confirmed_at"`
}

type SourceStatus struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Docker      string `json:"docker"`
	Database    string `json:"database"`
	Error       string `json:"error"`
	ToolVersion string `json:"tool_version"`
}

type LocalSources struct {
	Path, Secrets, Confirmation string
	ToolVersion                 func(context.Context, Source, string) (string, error)
	RepositoryStatus            func(context.Context) (string, bool)
	CheckError                  func() string

	reloadMu sync.Mutex
	mu       sync.RWMutex
	sources  []Source
	sender   module.Sender
}

func (s *LocalSources) Module() module.Module {
	return module.Module{Name: "backup", Start: s.start, Reload: s.Reload}
}

func (s *LocalSources) start(ctx context.Context, sender module.Sender) error {
	s.reloadMu.Lock()
	s.sender = sender
	s.reloadMu.Unlock()
	return s.Reload(ctx)
}

func (s *LocalSources) Lookup(name string) (Source, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, source := range s.sources {
		if source.Name == name {
			return source, true
		}
	}
	return Source{}, false
}

func (s *LocalSources) Reload(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	var sources []Source
	file, fileErr := os.Open(s.Path)
	if fileErr == nil {
		sources, fileErr = ParseSources(file, s.Secrets)
		_ = file.Close()
	} else if errors.Is(fileErr, os.ErrNotExist) {
		fileErr = nil
	}
	if fileErr != nil {
		sources = append(sources, s.sources...)
	}
	status := AgentStatus{Sources: make([]SourceStatus, 0, len(sources))}
	if s.RepositoryStatus != nil {
		version, initialized := s.RepositoryStatus(ctx)
		status.ResticVersion, status.Repo.Initialized = cutString(version, 200), initialized
	}
	if value, err := os.ReadFile(s.Confirmation); err == nil {
		if confirmed, err := time.Parse(time.RFC3339, strings.TrimSpace(string(value))); err == nil {
			unix := confirmed.Unix()
			status.Repo.PasswordConfirmedAt = &unix
		}
	}
	seen := make(map[string]bool)
	var checkError string
	var unreportable int
	if s.CheckError != nil {
		checkError = s.CheckError()
	}
	for i := range sources {
		source := &sources[i]
		if fileErr != nil {
			source.Error = fileErr.Error()
		} else if source.Error == "" {
			if checkError != "" {
				source.Error = checkError
			} else {
				source.Tool, source.ToolVersion, source.Error = s.probe(ctx, *source)
			}
		}
		if !sourceName.MatchString(source.Name) || !reportableType(source.Type) {
			unreportable++
			continue
		}
		if !seen[source.Name] && len(status.Sources) < 100 {
			seen[source.Name] = true
			status.Sources = append(status.Sources, SourceStatus{
				Name: source.Name, Type: source.Type, Database: cutString(source.Database, 255), Docker: cutString(source.Docker, 128),
				Error: cutString(source.Error, 500), ToolVersion: cutString(source.ToolVersion, 200),
			})
		}
	}
	s.mu.Lock()
	s.sources = sources
	s.mu.Unlock()
	if fileErr != nil {
		slog.WarnContext(ctx, "invalid database source file", "error", redact.String(fileErr.Error()))
	}
	if unreportable != 0 {
		slog.WarnContext(ctx, "database sources have an invalid name or type", "count", unreportable)
	}
	if s.sender != nil {
		data, err := json.Marshal(status)
		if err != nil {
			return err
		}
		return s.sender.Durable("report", proto.Report{Name: "backup.agent_status", Data: data})
	}
	return nil
}

func reportableType(typ string) bool { return typ == "postgres" || typ == "mysql" || typ == "sqlite" }

func (s *LocalSources) probe(ctx context.Context, source Source) (string, string, string) {
	tools := []string{"pg_dump"}
	switch source.Type {
	case "sqlite":
		tools = []string{"sqlite3"}
	case "mysql":
		tools = []string{"mariadb-dump", "mysqldump"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, tool := range tools {
		version, err := s.ToolVersion(ctx, source, tool)
		if err == nil {
			line, _, _ := strings.Cut(version, "\n")
			return tool, strings.TrimSpace(line), ""
		}
		if !errors.Is(err, os.ErrNotExist) {
			return tool, "", fmt.Sprintf("%s version check failed", tool)
		}
	}
	return "", "", tools[0] + " not found"
}

type Execer interface {
	Exec(ctx context.Context, container string, argv, env []string, stdin io.Reader, stdout, stderr io.Writer) (int, error)
}

func ToolProbe(docker Execer, search string) func(context.Context, Source, string) (string, error) {
	return func(ctx context.Context, source Source, tool string) (string, error) {
		var output firstLine
		if source.Docker != "" {
			var diagnostic firstLine
			code, err := docker.Exec(ctx, source.Docker, []string{tool, "--version"}, nil, nil, &output, &diagnostic)
			switch {
			case err != nil:
				return "", err
			case code == 127 || code != 0 && strings.Contains(diagnostic.String(), "executable file not found"):
				return "", os.ErrNotExist
			case code != 0:
				return "", fmt.Errorf("version check exited with code %d", code)
			}
		} else {
			code, err := runProcess(ctx, []string{tool, "--version"}, search, nil, &output, io.Discard, true)
			if err != nil {
				return "", err
			}
			if code != 0 {
				return "", fmt.Errorf("version check exited with code %d", code)
			}
		}
		return output.String(), nil
	}
}

type firstLine struct {
	strings.Builder
	done bool
}

func (l *firstLine) Write(p []byte) (int, error) {
	for _, b := range p {
		if b == '\n' || l.Len() == 200 {
			l.done = true
		}
		if l.done {
			break
		}
		_ = l.WriteByte(b)
	}
	return len(p), nil
}

func cutString(value string, maxBytes int) string {
	value = strings.ToValidUTF8(value, "")
	if len(value) <= maxBytes {
		return value
	}
	for !utf8.RuneStart(value[maxBytes]) {
		maxBytes--
	}
	return value[:maxBytes]
}
