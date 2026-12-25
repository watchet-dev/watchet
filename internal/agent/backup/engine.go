package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
)

const (
	DefaultCacheDir = "/var/cache/watchet-agent"
	DefaultRestic   = "/usr/local/lib/watchet-agent/restic"
	oldRestic       = "restic 0.17.1 or newer required"
)

type Options struct {
	Restic, Etc, Databases, Cache, Self, Search, HubSocket, AgentToken string
	ServerID                                                           func() string
	Clock                                                              clock.Clock
	Docker                                                             Execer
	// CAFile is the agent's additional trust root (WATCHET_AGENT_CA_FILE), given to restic as RESTIC_CACERT.
	CAFile string
}

type Engine struct {
	options                 Options
	local                   LocalSources
	configured, ready       chan struct{}
	configOnce, utilityOnce sync.Once
	// readyMu orders close(ready) against reload: a reload before ready sets reloadPending, applied before ready opens.
	readyMu         sync.Mutex
	reloadPending   bool
	repoMu          sync.RWMutex
	repoURL, server string
	version         string
	// blocked is why backups cannot run on this host (an unusable cache, an old restic); "" when they can.
	blocked string
}

func New(options Options) *Engine {
	if options.Clock == nil {
		options.Clock = clock.Real()
	}
	secrets := filepath.Join(options.Etc, "secrets")
	file := options.Databases
	if file == "" {
		file = filepath.Join(options.Etc, "databases.yaml")
	}
	e := &Engine{options: options, configured: make(chan struct{}), ready: make(chan struct{})}
	e.local = LocalSources{
		Path: file, Secrets: secrets, Confirmation: filepath.Join(secrets, "restic.confirmed"),
		ToolVersion: ToolProbe(options.Docker, options.Search), RepositoryStatus: e.repositoryStatus,
		CheckError: func() string { return e.blocked },
	}
	return e
}

func (e *Engine) Register(modules *module.Registry, commands *cmd.Registry) error {
	if err := modules.Register(module.Module{Name: "backup", Start: e.start, Reload: e.reload, ApplyConfig: e.apply}); err != nil {
		return err
	}
	if err := commands.Register("backup.run", cmd.Spec{
		Queue: "restic", Recovery: cmd.Rerun,
		Run: func(ctx context.Context, args json.RawMessage, progress func(any)) (any, error) {
			return e.run(ctx, args, progress), nil
		},
	}); err != nil {
		return err
	}
	return commands.Register("backup.maintain", cmd.Spec{
		Queue: "restic", Recovery: cmd.Rerun,
		Run: func(ctx context.Context, args json.RawMessage, progress func(any)) (any, error) {
			return e.maintain(ctx, args, progress), nil
		},
	})
}

func (e *Engine) apply(data json.RawMessage) error {
	var config struct {
		URL string `json:"repo_url"`
	}
	if json.Unmarshal(data, &config) != nil {
		return errors.New("invalid backup configuration")
	}
	server := e.options.ServerID()
	if !ValidRepositoryURL(e.options.HubSocket, server, config.URL) {
		return errors.New("invalid backup repository URL")
	}
	e.repoMu.Lock()
	e.repoURL, e.server = config.URL, server
	e.repoMu.Unlock()
	e.configOnce.Do(func() { close(e.configured) })
	return nil
}

// ValidRepositoryURL verifies the authenticated server's repository origin and path.
func ValidRepositoryURL(hubURL, server, repository string) bool {
	hub, hubErr := url.Parse(hubURL)
	repo, repoErr := url.Parse(repository)
	if hubErr != nil || repoErr != nil || !idPattern.MatchString(server) || hub.Hostname() == "" {
		return false
	}
	scheme := "https"
	if hub.Scheme == "ws" || hub.Scheme == "http" {
		scheme = "http"
	}
	return repo.Scheme == scheme && strings.EqualFold(repo.Hostname(), hub.Hostname()) &&
		originPort(repo, scheme) == originPort(hub, scheme) && repo.User == nil && repo.RawQuery == "" && !repo.ForceQuery &&
		!strings.Contains(repository, "#") && repo.EscapedPath() == "/api/watchet/restic/"+server+"/"
}

func originPort(origin *url.URL, scheme string) string {
	if port := origin.Port(); port != "" {
		return port
	}
	if scheme == "http" {
		return "80"
	}
	return "443"
}

func (e *Engine) start(ctx context.Context, sender module.Sender) error {
	// An unusable cache stops only backups: the rest of the agent keeps running, and the reason reaches the hub
	// in the source status and in every refused run.
	if err := e.prepareCache(); err != nil {
		e.blocked = err.Error()
		slog.WarnContext(ctx, "backups disabled", "error", err)
	}
	go func() {
		select {
		case <-e.configured:
		case <-ctx.Done():
			return
		}
		check, cancel := clock.WithTimeout(ctx, e.options.Clock, 10*time.Second)
		defer cancel()
		var output firstLine
		code, err := runProcess(check, []string{e.options.Restic, "version"}, e.options.Search, e.baseEnvironment(), &output, io.Discard, true)
		e.version = output.String()
		if e.blocked == "" && (err != nil || code != 0 || !supportedRestic(e.version)) {
			e.blocked = oldRestic
		}
		if err := e.local.start(ctx, sender); err != nil {
			slog.WarnContext(ctx, "cannot send backup source status", "error", err)
		}
		// A reload that came during the start is applied before ready opens, so a waiting command reads the
		// edited sources.
		for {
			e.readyMu.Lock()
			if !e.reloadPending {
				close(e.ready)
				e.readyMu.Unlock()
				break
			}
			e.reloadPending = false
			e.readyMu.Unlock()
			if err := e.local.Reload(ctx); err != nil {
				slog.WarnContext(ctx, "cannot reload backup sources", "error", err)
			}
		}
	}()
	return nil
}

func (e *Engine) reload(ctx context.Context) error {
	e.readyMu.Lock()
	select {
	case <-e.ready:
		e.readyMu.Unlock()
		return e.local.Reload(ctx)
	default:
	}
	// The first read may have parsed the file already, and the repository URL and restic version are not known
	// yet: the start reloads once it is ready (S5-CONF-3).
	e.reloadPending = true
	e.readyMu.Unlock()
	return nil
}

func (e *Engine) waitReady(ctx context.Context) string {
	select {
	case <-e.ready:
		return e.blocked
	default:
	}
	timer := e.options.Clock.NewTimer(time.Minute)
	defer timer.Stop()
	select {
	case <-e.ready:
		return e.blocked
	case <-timer.C():
		return "backup module not ready"
	case <-ctx.Done():
		return "backup module not ready"
	}
}

func (e *Engine) repositoryStatus(ctx context.Context) (string, bool) {
	if e.blocked != "" {
		return e.version, false
	}
	if _, err := e.repositoryPassword(); err != nil {
		return e.version, false
	}
	ctx, cancel := clock.WithTimeout(ctx, e.options.Clock, 10*time.Second)
	defer cancel()
	code, err := runProcess(ctx, e.resticArgs("cat", "config"), e.options.Search, e.environment(), io.Discard, io.Discard, true)
	return e.version, err == nil && code == 0
}

var (
	idPattern     = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`)
	resticVersion = regexp.MustCompile(`^restic ([0-9]+)\.([0-9]+)\.([0-9]+)( |$)`)
)

func supportedRestic(version string) bool {
	parts := resticVersion.FindStringSubmatch(version)
	if parts == nil {
		return false
	}
	major, _ := strconv.Atoi(parts[1])
	minor, _ := strconv.Atoi(parts[2])
	patch, _ := strconv.Atoi(parts[3])
	return major > 0 || minor > 17 || minor == 17 && patch >= 1
}

func (e *Engine) prepareCache() error {
	err := os.MkdirAll(e.tempDir(), 0o700)
	if err == nil {
		err = CleanTemp(e.tempDir())
	}
	if err == nil {
		return nil
	}
	var path *fs.PathError
	if errors.As(err, &path) {
		err = path.Err
	}
	return fmt.Errorf("cannot use %s: %w; run the install command again or sudo chown watchet-agent: %s",
		e.options.Cache, err, e.options.Cache)
}

func (e *Engine) tempDir() string { return filepath.Join(e.options.Cache, "tmp") }

func (e *Engine) repositoryPasswordFile() string {
	return filepath.Join(e.options.Etc, "secrets", "restic.pw")
}

func (e *Engine) repositoryPassword() (string, error) {
	value, err := os.ReadFile(e.repositoryPasswordFile())
	return strings.TrimSuffix(strings.TrimSuffix(string(value), "\n"), "\r"), err
}

func (e *Engine) baseEnvironment() []string {
	return []string{"PATH=" + e.options.Search, "HOME=" + e.options.Cache, "TMPDIR=" + e.tempDir(), "GOGC=50"}
}

func (e *Engine) environment() []string {
	e.repoMu.RLock()
	defer e.repoMu.RUnlock()
	variables := append(e.baseEnvironment(), "RESTIC_REPOSITORY=rest:"+e.repoURL, "RESTIC_REST_USERNAME="+e.server,
		"RESTIC_REST_PASSWORD="+e.options.AgentToken, "RESTIC_PASSWORD_FILE="+e.repositoryPasswordFile(),
		"RESTIC_CACHE_DIR="+filepath.Join(e.options.Cache, "restic"))
	if e.options.CAFile != "" {
		variables = append(variables, "RESTIC_CACERT="+e.options.CAFile)
	}
	return variables
}

// SetupRepositoryCommand prepares the module's restic invocation for setup, which runs as root: it must not leave
// root's files in the service's cache, where restic would then fail on every backup, nor read anything as root from a
// directory the service can write.
func SetupRepositoryCommand(options Options, server, repository string, args ...string) LocalCommand {
	e := New(options)
	e.server, e.repoURL = server, repository
	env := e.environment()
	for i, assignment := range env {
		if strings.HasPrefix(assignment, "HOME=") {
			env[i] = "HOME=" + NoHome
		}
	}
	return LocalCommand{Argv: e.resticArgs(append([]string{"--no-cache"}, args...)...), Search: options.Search, Env: env}
}

// NoHome is the home directory of the commands setup runs as root: none, so that no client reads its settings there.
const NoHome = "/nonexistent"

func (e *Engine) resticArgs(args ...string) []string {
	e.utilityOnce.Do(func() {
		for _, tool := range []string{"nice", "ionice"} {
			if _, err := toolPath(tool, e.options.Search); err != nil {
				slog.Info("restic scheduling utility unavailable", "tool", tool)
			}
		}
	})
	var argv []string
	if path, err := toolPath("nice", e.options.Search); err == nil {
		argv = append(argv, path, "-n", "10")
	}
	if path, err := toolPath("ionice", e.options.Search); err == nil {
		argv = append(argv, path, "-c3")
	}
	return append(append(argv, e.options.Restic, "-o", "rest.connections=2", "--json"), args...)
}
