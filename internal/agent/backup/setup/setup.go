// Package setup provisions database sources and the agent's repository password.
package setup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	"github.com/watchet-dev/watchet/internal/agent/config"
	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/release"
)

type Docker interface {
	backup.Execer
	RunningContainers(context.Context) ([]docker.Container, error)
	InspectConfig(context.Context, string) (docker.ContainerConfig, error)
}

type Options struct {
	backup.Options
	// AgentVersion is the build's version, from cmd/agent: it names the release whose installer adds restic.
	AgentVersion string
	Etc          string
	UID, GID     int
	TestMode     bool
	Terminal     bool
	Out          io.Writer
	Now          func() time.Time
	HTTPClient   func(string) (*http.Client, error)
	Docker       Docker
	RunLocal     func(context.Context, backup.LocalCommand) (int, error)
}

type flags struct {
	laravel, databases       directories
	supplied, existing, file string
	dryRun, yes, rotate      bool
	previous                 []backup.Source // the entries of databases.yaml
}

type directories []string

func (d *directories) String() string { return strings.Join(*d, ",") }
func (d *directories) Set(value string) error {
	*d = append(*d, value)
	return nil
}

func Run(ctx context.Context, args []string, in io.Reader, options Options) int {
	if options.Etc == "" {
		options.Etc = options.Options.Etc
	}
	if len(args) == 0 || (args[0] != "setup" && args[0] != "password") {
		fmt.Fprintln(options.Out, "usage: watchet-agent backup setup | password [--confirm]")
		return 2
	}
	if args[0] == "setup" && !options.TestMode && options.UID != 0 || args[0] == "password" && options.UID != 0 {
		fmt.Fprintln(options.Out, "backup "+args[0]+" requires root")
		return 1
	}
	if !options.TestMode {
		group, err := user.LookupGroup("watchet-agent")
		if err != nil {
			fmt.Fprintln(options.Out, "watchet-agent group is missing")
			return 1
		}
		options.GID, err = strconv.Atoi(group.Gid)
		if err != nil {
			return 1
		}
	}
	if args[0] == "password" {
		return options.passwordCommand(args[1:])
	}
	return options.setup(ctx, args[1:], bufio.NewReader(in))
}

func (o Options) setup(ctx context.Context, args []string, in *bufio.Reader) int {
	var opts flags
	set := flag.NewFlagSet("backup setup", flag.ContinueOnError)
	set.SetOutput(o.Out)
	set.Var(&opts.laravel, "laravel", "Laravel project directory")
	set.Var(&opts.databases, "database", "database to use when admin discovery is unavailable (repeatable)")
	set.StringVar(&opts.supplied, "repo-password-file", "", "existing repository password file")
	set.StringVar(&opts.existing, "existing-user", "", "database backup user")
	set.StringVar(&opts.file, "password-file", "", "database backup user password file")
	set.BoolVar(&opts.dryRun, "dry-run", false, "show planned changes")
	set.BoolVar(&opts.yes, "yes", false, "select all sources")
	set.BoolVar(&opts.rotate, "rotate", false, "rotate database backup user passwords")
	if set.Parse(args) != nil || set.NArg() != 0 || (opts.existing == "") != (opts.file == "") || len(opts.databases) != 0 && opts.existing == "" {
		return 2
	}
	for _, name := range opts.databases {
		if !validDatabaseName(name) || systemDatabase(name) || name == "<database>" {
			return o.fail("invalid database name")
		}
	}
	if !opts.yes && !o.Terminal {
		return o.fail("use --yes")
	}
	existingPassword := ""
	if opts.existing != "" {
		value, err := readFile(opts.file)
		if err != nil {
			return o.fail("cannot read database backup user password")
		}
		existingPassword = strings.TrimSuffix(string(value), "\n")
		if len(existingPassword) < 8 {
			return o.fail("database backup user password must be at least 8 bytes")
		}
	}
	self, err := o.hubIdentity(ctx)
	if err != nil {
		return o.fail(err.Error())
	}
	// Without restic every repository command fails with exit 127 from its nice/ionice wrapper, and
	// only after the questions and a new repository password; stop here with the way to install it.
	if !opts.dryRun && !executable(o.Restic) {
		return o.fail(resticMissing(o.Restic, o.AgentVersion))
	}
	path := filepath.Join(o.Etc, "databases.yaml")
	original, err := readFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return o.fail("cannot read databases.yaml")
	}
	var previous []backup.Source
	if len(original) != 0 {
		previous, err = backup.ParseSources(bytes.NewReader(original), o.secretDir())
		if err != nil {
			return o.fail(err.Error())
		}
		opts.previous = previous
	}
	// A server set up before may have a new, empty repository on the hub (S14-TGT-13), which needs no database that
	// setup can reach.
	rerun := !opts.dryRun && len(previous) != 0 && o.hasPassword()
	if rerun {
		if err := o.initRepository(ctx, self, opts.supplied); err != nil {
			return o.fail(err.Error())
		}
	}
	sources := o.discover(ctx, opts, previous)
	if len(sources) == 0 {
		fmt.Fprintln(o.Out, "No supported databases found")
		return 0
	}
	for i, candidate := range sources {
		fmt.Fprintf(o.Out, "%d. %s %s → %s\n", i+1, candidate.server.label(), firstNonEmpty(candidate.source.Database, candidate.source.Path, "(unknown database)"), candidate.source.Name)
	}
	if !opts.yes {
		fmt.Fprintln(o.Out, "Select all, none, or a comma-separated list of numbers")
	}
	indices, err := choose(in, len(sources), o.Terminal, opts.yes)
	if err != nil {
		return o.fail(err.Error())
	}
	if len(indices) == 0 {
		return 0
	}
	var ready bool
	for _, index := range indices {
		candidate := sources[index]
		ready = ready || !candidate.server.Manual || opts.existing != "" && candidate.source.Database != ""
	}
	if !opts.dryRun && !rerun && ready {
		if opts.supplied == "" {
			if err := o.refuseOldRepository(ctx, self); err != nil {
				return o.fail(err.Error())
			}
		}
		if err := o.ensurePassword(in, opts.supplied, opts.yes); err != nil {
			return o.fail(err.Error())
		}
		if err := o.initRepository(ctx, self, opts.supplied); err != nil {
			return o.fail(err.Error())
		}
	}
	completed, restart, status := o.configure(ctx, in, sources, indices, opts, existingPassword)
	if opts.dryRun || len(completed) == 0 {
		return status
	}
	updated, err := appendYAML(original, completed, o.secretDir())
	if err != nil {
		return o.fail(err.Error())
	}
	if !bytes.Equal(original, updated) {
		if err := o.atomicWrite(path, updated); err != nil {
			return o.fail("cannot write databases.yaml")
		}
	}
	for _, source := range completed {
		if !o.testDump(ctx, source) && status == 0 {
			status = 1
		}
	}
	if err := o.reload(ctx, restart); err != nil && status == 0 {
		return o.fail(err.Error())
	}
	return status
}

func (o Options) fail(reason string) int {
	fmt.Fprintln(o.Out, reason)
	return 1
}

type identity struct {
	ServerID string `json:"server_id"`
	RepoURL  string `json:"repo_url"`
	token    string
	origin   string
	caFile   string
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func (o Options) hubIdentity(ctx context.Context) (identity, error) {
	value, err := readFile(filepath.Join(o.Etc, "agent.env"))
	if err != nil {
		return identity{}, errors.New("cannot read agent configuration")
	}
	env := parseEnv(bytes.NewReader(value))
	origin, err := config.Origin(env["WATCHET_HUB_URL"])
	token := env["WATCHET_AGENT_TOKEN"]
	if err != nil || !config.ValidToken(token) {
		return identity{}, errors.New("invalid agent configuration")
	}
	client, err := o.HTTPClient(env["WATCHET_AGENT_CA_FILE"])
	if err != nil {
		return identity{}, errors.New("cannot configure hub connection")
	}
	checked := *client
	checked.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	endpoint := *origin
	endpoint.Path = "/api/watchet/agent/self"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return identity{}, errors.New("invalid hub endpoint")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := checked.Do(request)
	if err != nil {
		return identity{}, errors.New("cannot reach hub")
	}
	defer response.Body.Close()
	var result identity
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&result) != nil ||
		!backup.ValidRepositoryURL(origin.String(), result.ServerID, result.RepoURL) {
		return identity{}, errors.New("hub did not return this agent's backup repository")
	}
	result.token, result.origin, result.caFile = token, origin.String(), env["WATCHET_AGENT_CA_FILE"]
	return result, nil
}

// refuseOldRepository keeps a reinstalled server from making a new repository password: its backups on the hub need the
// old one, and whoever saves the new "only key" over it loses them (S5-SET-18). Any password shows whether there is a
// repository: a wrong one ends with another exit code than none at all.
func (o Options) refuseOldRepository(ctx context.Context, id identity) error {
	if _, err := os.Stat(filepath.Join(o.secretDir(), "restic.pw")); !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	options := o.Options
	options.Etc, options.AgentToken, options.CAFile = o.Etc, id.token, id.caFile
	command := backup.SetupRepositoryCommand(options, id.ServerID, id.RepoURL, "cat", "config")
	command.Env = slices.DeleteFunc(command.Env, func(assignment string) bool {
		return strings.HasPrefix(assignment, "RESTIC_PASSWORD_FILE=")
	})
	command.Env = append(command.Env, "RESTIC_PASSWORD=watchet-setup-probe")
	code, err := o.run(ctx, command)
	switch {
	case err != nil:
		return errors.New("cannot check repository")
	case code == 10:
		return nil
	case code == 0 || code == 12:
		return errOldRepository
	default:
		return fmt.Errorf("repository check exited with code %d", code)
	}
}

func (o Options) initRepository(ctx context.Context, id identity, supplied string) error {
	if err := o.dropForeignCache(); err != nil {
		return err
	}
	options := o.Options
	options.Etc, options.AgentToken, options.CAFile = o.Etc, id.token, id.caFile
	err := initializeRepository(ctx, func(ctx context.Context, args ...string) (int, error) {
		command := backup.SetupRepositoryCommand(options, id.ServerID, id.RepoURL, args...)
		return o.run(ctx, command)
	})
	if !errors.Is(err, errWrongRepoPassword) || supplied == "" {
		return err
	}
	password, err := suppliedPassword(supplied)
	if err != nil {
		return err
	}
	command := backup.SetupRepositoryCommand(options, id.ServerID, id.RepoURL, "cat", "config")
	for i, assignment := range command.Env {
		if strings.HasPrefix(assignment, "RESTIC_PASSWORD_FILE=") {
			command.Env[i] = "RESTIC_PASSWORD_FILE=" + supplied
		}
	}
	if code, err := o.run(ctx, command); err != nil || code != 0 {
		return errWrongRepoPassword
	}
	if err := o.writeSecret("restic.pw", password+"\n"); err != nil {
		return err
	}
	return o.confirmPassword()
}

func (o Options) run(ctx context.Context, command backup.LocalCommand) (int, error) {
	if o.RunLocal != nil {
		return o.RunLocal(ctx, command)
	}
	return command.Run(ctx)
}

// localEnv is the environment of commands that run as root or as a database's administrator. Their home is never the
// cache: the service account owns it, and database clients run what the option files in their home tell them.
func (o Options) localEnv() []string {
	return []string{"PATH=" + o.Search, "HOME=" + backup.NoHome, "GOGC=50"}
}

// dropForeignCache removes a restic cache that belongs to another user than the service. Setup used to create one as
// root, and restic does not run with a cache it cannot open.
func (o Options) dropForeignCache() error {
	if o.TestMode {
		return nil
	}
	account, err := userCredentials("watchet-agent")
	if err != nil {
		return errors.New("watchet-agent user is unavailable")
	}
	return dropCacheUnlessOwned(filepath.Join(o.Cache, "restic"), account.Uid)
}

func dropCacheUnlessOwned(cache string, uid uint32) error {
	entries, err := os.ReadDir(cache)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("cannot read the backup cache left by an earlier setup")
	}
	paths := []string{cache}
	for _, entry := range entries {
		paths = append(paths, filepath.Join(cache, entry.Name()))
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			continue
		}
		if owner, ok := info.Sys().(*syscall.Stat_t); ok && owner.Uid != uid {
			if err := os.RemoveAll(cache); err != nil {
				return errors.New("cannot remove the backup cache left by an earlier setup")
			}
			return nil
		}
	}
	return nil
}

func userCredentials(name string) (*syscall.Credential, error) {
	account, err := user.Lookup(name)
	if err != nil {
		return nil, err
	}
	uid, uidErr := strconv.ParseUint(account.Uid, 10, 32)
	gid, gidErr := strconv.ParseUint(account.Gid, 10, 32)
	groups, groupsErr := account.GroupIds()
	if err := errors.Join(uidErr, gidErr, groupsErr); err != nil {
		return nil, err
	}
	credential := &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	for _, group := range groups {
		id, err := strconv.ParseUint(group, 10, 32)
		if err != nil {
			return nil, err
		}
		credential.Groups = append(credential.Groups, uint32(id))
	}
	return credential, nil
}

func (s databaseServer) label() string {
	if s.Kind == "postgres" && s.Socket != "" && s.port() != 5432 {
		return filepath.Join(s.Socket, ".s.PGSQL."+strconv.Itoa(s.port()))
	}
	if s.Container == "" && s.Socket == "" && (s.Beside || s.port() != defaultPort(s.Kind)) {
		return s.Kind + " on port " + strconv.Itoa(s.port())
	}
	return firstNonEmpty(s.Container, s.Socket, s.Kind)
}

func (s databaseServer) port() int {
	if s.Port != 0 {
		return s.Port
	}
	return defaultPort(s.Kind)
}

// key names a server's password file. A port is a server of its own: a project's dotenv file may name any port, and what
// listens there must not get the password of another server.
func (s databaseServer) key() string {
	if s.Container != "" {
		return "docker-" + s.Container
	}
	if s.Beside || s.port() != defaultPort(s.Kind) {
		return "host-" + s.Kind + "-" + strconv.Itoa(s.port())
	}
	return "host-" + s.Kind
}

// errPasswordMissing: the backup user exists but its password is lost; only --rotate may set a new one (S5-SET-14).
var errPasswordMissing = errors.New("backup user exists but its password file is missing")

func (o Options) databasePassword(server databaseServer, rotate, exists bool) (string, error) {
	if !rotate {
		value, err := readFile(filepath.Join(o.secretDir(), server.key()+".pw"))
		if err == nil && len(value) > 0 {
			return strings.TrimSuffix(string(value), "\n"), nil
		}
		if exists {
			return "", errPasswordMissing
		}
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	var password [32]byte
	for i := range password {
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		password[i] = alphabet[index.Int64()]
	}
	return string(password[:]), nil
}

// resticMissing names the install command of the agent's own release with --backup (S8-BAK-1). A build that is not
// a release has no published script, so only the advice remains.
func resticMissing(path, agentVersion string) string {
	text := "restic is not installed at " + path + ". Rerun the agent installer with --backup"
	if !release.Stable(agentVersion) {
		return text + "."
	}
	return text + ":\n  curl -fsSL '" + release.Repository + "/releases/download/v" + strings.TrimPrefix(agentVersion, "v") +
		"/install-agent.sh' | sudo sh -s -- --backup"
}
