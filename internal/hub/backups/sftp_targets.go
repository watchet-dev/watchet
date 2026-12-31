package backups

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/sftp"
)

const (
	sshKeyTable     = "backup_ssh_keys"
	sshKeyCol       = "private_key"
	targetLowAlert  = "backup_target_low"
	authKey         = "key"
	authPassword    = "password"
	serverDialLimit = 30 * time.Second
	// pruneServersLimit leaves the hourly maintenance time for the rest of its work.
	pruneServersLimit = 20 * time.Minute
	// spaceLimit bounds asking one server for its free space.
	spaceLimit = 30 * time.Second
	// refusedLoginPause keeps a login that no longer works from the server, whose protection would block the hub.
	refusedLoginPause = 10 * time.Minute
)

// targetRefusals are the reasons of a run that failed on its SFTP server (S19-STO-8); internal/hub/alerttext
// translates them.
var targetRefusals = map[string]string{
	"target_full":        "no space is left on the SFTP server",
	"target_host_key":    "the SFTP server shows another host key: accept it in the storage settings",
	"target_denied":      "the SFTP server refused access",
	"target_unreachable": "the SFTP server could not be reached",
	"target_blocked":     "the network rules of the workspace do not allow the address of the SFTP server",
	"target_missing":     "the repository is not on the SFTP server: check that its disk is mounted",
}

// WorkspaceDial opens a connection through a workspace's egress (S19-CON-1).
type WorkspaceDial func(ctx context.Context, workspace, network, address string) (net.Conn, error)

// serverSessions shares one session per target (S19-CON-2) and remembers how its last request ended (S19-TGT-9).
type serverSessions struct {
	dial   WorkspaceDial
	now    func() time.Time
	mu     sync.Mutex
	open   map[string]*serverSession
	errors map[string]serverError
}

type serverSession struct {
	config sftp.Config
	ready  chan struct{}
	client *sftp.Client
	err    error
	at     time.Time
}

type serverError struct {
	class, op string
	at        int64
}

// UseServers enables workspace storage on SFTP servers.
func (s *Storage) UseServers(dial WorkspaceDial) {
	s.servers = &serverSessions{dial: dial, now: s.clock.Now, open: map[string]*serverSession{}, errors: map[string]serverError{}}
}

func (p *serverSessions) dialer(workspace string) sftp.Dial {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		return p.dial(ctx, workspace, network, address)
	}
}

func (s *serverSession) usable(cfg sftp.Config, now time.Time) bool {
	if s == nil || s.config != cfg {
		return false
	}
	select {
	case <-s.ready:
		return s.refused(now) || s.err == nil && s.client.Use()
	default:
		return true
	}
}

// refused tells of a ready session whose login the server did not take a moment ago.
func (s *serverSession) refused(now time.Time) bool {
	return errors.Is(s.err, sftp.ErrAuth) && now.Before(s.at.Add(refusedLoginPause))
}

func (p *serverSessions) client(ctx context.Context, target, workspace string, cfg sftp.Config) (*sftp.Client, error) {
	p.mu.Lock()
	session := p.open[target]
	if !session.usable(cfg, p.now()) {
		session = &serverSession{config: cfg, ready: make(chan struct{})}
		p.open[target] = session
		// The session outlives the request that opens it, and others wait for it too.
		go func(ctx context.Context) {
			ctx, cancel := context.WithTimeout(ctx, serverDialLimit)
			defer cancel()
			session.client, session.err = sftp.Connect(ctx, cfg, p.dialer(workspace))
			session.at = p.now()
			close(session.ready)
			if session.err == nil {
				<-session.client.Ended()
			}
			if !errors.Is(session.err, sftp.ErrAuth) {
				p.drop(target, session)
			}
		}(context.WithoutCancel(ctx))
	}
	p.mu.Unlock()
	select {
	case <-session.ready:
		return session.client, session.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// drop forgets an ended session and the login it holds.
func (p *serverSessions) drop(target string, session *serverSession) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open[target] == session {
		delete(p.open, target)
	}
}

func (p *serverSessions) note(target, op string, err error, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		p.errors[target] = serverError{class: storageReason(err), op: op, at: now.UnixMilli()}
		return
	}
	switch last := p.errors[target]; last.class {
	case "unreachable", "host_key", "blocked":
		// The server answers again, whatever was asked.
		delete(p.errors, target)
	default:
		if !outlives(last.op, op) {
			delete(p.errors, target)
		}
	}
}

// forget starts anew with a target whose login or host key was saved after a probe.
func (p *serverSessions) forget(target string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.errors, target)
	delete(p.open, target)
}

func (p *serverSessions) lastError(target string) (string, *int64) {
	if p == nil {
		return "", nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	last, ok := p.errors[target]
	if !ok {
		return "", nil
	}
	return last.class, &last.at
}

// sftpRepository is a repository on a workspace's SFTP server.
func (s *Storage) sftpRepository(ctx context.Context, repo policyRepo) (repoObjects, error) {
	target, in, err := s.openTarget(ctx, s.db.Reader(), repo.place.target)
	if err != nil {
		return nil, err
	}
	return &sftpObjects{
		connect: func(ctx context.Context) (*sftp.Client, error) {
			return s.servers.client(ctx, target.ID, repo.workspace, in.server())
		},
		base: target.Path, location: repo.place.location, spoolDir: s.spoolDir, now: s.clock.Now,
		note: func(op string, err error) {
			s.servers.note(target.ID, op, err, s.clock.Now())
			if s.policy != nil && err == nil {
				s.policy.targetWorked(repo, op)
			}
		},
	}, nil
}

// openTarget reads a target with its secret, which a purged workspace has none of.
func (s *Storage) openTarget(ctx context.Context, q db.Querier, id string) (Target, TargetInput, error) {
	if s.targets == nil || s.servers == nil {
		return Target{}, TargetInput{}, errors.New("workspace storage is not enabled")
	}
	target, sealed, err := targetWithSecret(ctx, q, id)
	if err != nil {
		return target, TargetInput{}, err
	}
	if sealed == nil {
		return target, TargetInput{}, forbiddenStorage
	}
	secret, err := s.targets.keys.Open(targetTable, targetSecretCol, id, *sealed)
	return target, targetInput(target, string(secret)), err
}

// refuseTarget keeps why a repository's storage failed, for the run that fails of it.
func (p *storagePolicy) refuseTarget(repo policyRepo, op, class string) {
	st := p.track(repo)
	p.mu.Lock()
	defer p.mu.Unlock()
	st.refusal = storageRefusal{at: p.storage.clock.Now().UnixMilli(), code: "target_" + class, op: op}
	if _, known := targetRefusals[st.refusal.code]; !known {
		st.refusal = storageRefusal{}
	}
}

func (p *storagePolicy) targetWorked(repo policyRepo, op string) {
	st := p.track(repo)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ours := targetRefusals[st.refusal.code]; ours && !outlives(st.refusal.op, op) {
		st.refusal = storageRefusal{}
	}
}

// repositoryFound keeps whether an initialized repository is on its SFTP server, for the Storage card and the run that
// fails of it: a server whose disk is not mounted answers as if the repository had never been there (S19-STO-10).
// Each repository has its own answer, so another one on the same server does not hide it.
func (s *Storage) repositoryFound(repo policyRepo, found bool) {
	if !repo.place.sftp || s.policy == nil {
		return
	}
	var missing int64
	if found {
		s.policy.targetWorked(repo, opRepository)
	} else {
		missing = s.clock.Now().UnixMilli()
		s.policy.refuseTarget(repo, opRepository, "missing")
	}
	st := s.policy.track(repo)
	s.policy.mu.Lock()
	defer s.policy.mu.Unlock()
	st.missingMS = missing
}

// targetError is what the Storage card says about a target: how its server failed last, else that a repository is
// missing there.
func (s *Storage) targetError(target string) (string, *int64) {
	class, at := s.servers.lastError(target)
	if class != "" || s.policy == nil {
		return class, at
	}
	s.policy.mu.Lock()
	defer s.policy.mu.Unlock()
	var last int64
	for _, st := range s.policy.repos {
		if st.repo.place.target == target {
			last = max(last, st.missingMS)
		}
	}
	if last == 0 {
		return "", nil
	}
	return "missing", &last
}

// sftpFailure answers restic for a failed request to an SFTP server (S19-STO-8).
func (s *Storage) sftpFailure(ctx context.Context, repo policyRepo, failure *errSFTP) error {
	class := storageReason(failure.err)
	slog.WarnContext(ctx, "backup server request failed", "repo_id", repo.id, "op", failure.op, "class", class, "error", failure.err)
	if s.policy != nil {
		s.policy.refuseTarget(repo, failure.op, class)
	}
	if class == "full" {
		return &httpx.Error{Status: 507, Code: "target_full", Message: "no space is left on the backup server"}
	}
	return storageUnavailable(5 * time.Second)
}

func (in TargetInput) server() sftp.Config {
	cfg := sftp.Config{Host: in.Host, Port: in.Port, User: in.Username, HostKey: in.HostKey}
	if in.Auth == authKey {
		cfg.PrivateKey = in.privateKey
	} else {
		cfg.Password = in.Password
	}
	return cfg
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?(\.[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?)*$`)

// ServerAddress names a server before anything is known of it (S19-API-2).
type ServerAddress struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// Validate checks the address rules of S19-TGT-1.
func (a *ServerAddress) Validate() httpx.FieldErrors {
	fields := httpx.FieldErrors{}
	a.Host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(a.Host), "."))
	ip, err := netip.ParseAddr(a.Host)
	if len(a.Host) > 253 || err != nil && !hostName.MatchString(a.Host) || err == nil && ip.Zone() != "" {
		fields["host"] = httpx.FieldError{Code: "invalid", Message: "expected a host name or an IP address"}
	}
	if a.Port == 0 {
		a.Port = 22
	}
	if a.Port < 1 || a.Port > 65535 {
		fields["port"] = httpx.FieldError{Code: "invalid", Message: "expected 1 to 65535"}
	}
	return fields
}

// TargetLogin is another sign-in or host key for the current server; an empty part stays (S19-API-4).
type TargetLogin struct {
	Auth     string `json:"auth"`
	Password string `json:"password"`
	HostKey  string `json:"host_key"`
}

// Validate checks the login rules of S19-TGT-1.
func (l *TargetLogin) Validate() httpx.FieldErrors {
	fields := httpx.FieldErrors{}
	invalid := func(field, message string) { fields[field] = httpx.FieldError{Code: "invalid", Message: message} }
	if l.Auth == "" && l.HostKey == "" || l.Auth != "" && l.Auth != authKey && l.Auth != authPassword {
		invalid("auth", "expected key or password")
	}
	if hidden := strings.IndexFunc(l.Password, hiddenRune) >= 0; l.Auth == authPassword &&
		(l.Password == "" || len(l.Password) > 256 || hidden) || l.Auth != authPassword && l.Password != "" {
		invalid("password", "expected 1 to 256 characters")
	}
	if _, ok := sftp.ParseHostKey(l.HostKey); l.HostKey != "" && !ok {
		invalid("host_key", "expected the server's host key")
	}
	return fields
}

// validateServer checks the fields of an SFTP proposal (S19-TGT-1).
func (in *TargetInput) validateServer(invalid func(field, message string)) {
	if in.Endpoint != "" || in.Bucket != "" || in.Region != "" || in.Prefix != "" || in.AccessKeyID != "" ||
		in.SecretAccessKey != "" || in.PathStyle != nil {
		invalid("kind", "an SFTP server takes no bucket settings")
	}
	address := ServerAddress{in.Host, in.Port}
	login := TargetLogin{in.Auth, in.Password, in.HostKey}
	for _, fields := range []httpx.FieldErrors{address.Validate(), login.Validate()} {
		for field, problem := range fields {
			invalid(field, problem.Message)
		}
	}
	in.Host, in.Port = address.Host, address.Port
	if in.Auth == "" {
		invalid("auth", "expected key or password")
	}
	if in.HostKey == "" {
		invalid("host_key", "expected the server's host key")
	}
	if !s3.Printable(in.Username, 64) || strings.Contains(in.Username, " ") {
		invalid("username", "expected 1 to 64 printable characters without spaces")
	}
	if in.Path != "" {
		if !s3.Printable(in.Path, 256) || strings.Contains("/"+in.Path+"/", "/../") {
			invalid("path", "expected up to 256 printable characters and no .. segment")
		} else if in.Path = path.Clean(in.Path); in.Path == "." {
			in.Path = ""
		}
	}
}

func hostFingerprint(hostKey string) string {
	if key, ok := sftp.ParseHostKey(hostKey); ok {
		return sftp.Fingerprint(key)
	}
	return ""
}

// ServerKey is a host key to compare before it is pinned (S19-TGT-2).
type ServerKey struct {
	HostKey     string `json:"host_key"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

// ReadHostKey asks a server for its host key without signing in.
func (s *Storage) ReadHostKey(ctx context.Context, workspace string, at ServerAddress) (ServerKey, error) {
	ctx, cancel := context.WithTimeout(ctx, serverDialLimit)
	defer cancel()
	key, err := sftp.HostKey(ctx, at.Host, at.Port, s.servers.dialer(workspace))
	if err != nil {
		return ServerKey{}, serverProbe("connect", err)
	}
	return ServerKey{HostKey: sftp.FormatKey(key), Type: key.Type(), Fingerprint: sftp.Fingerprint(key)}, nil
}

// SSHKey returns the workspace's waiting public key, made on the first call (S19-TGT-3).
func (s *Storage) SSHKey(ctx context.Context, tx *db.Tx, workspace string) (string, error) {
	waiting, err := waitingSSHKey(ctx, tx, workspace)
	if err == nil || !errors.Is(err, db.ErrNotFound) {
		return waiting.public, err
	}
	private, public, err := sftp.NewKey()
	if err != nil {
		return "", err
	}
	sealed, err := s.targets.keys.Seal(sshKeyTable, sshKeyCol, workspace, []byte(private))
	if err != nil {
		return "", err
	}
	return public, insertSSHKey(ctx, tx, workspace, sshKey{public, sealed})
}

// UseWaitingKey fills in the workspace's waiting key for a sign-in with a key.
func (s *Storage) UseWaitingKey(ctx context.Context, q db.Querier, workspace string, in *TargetInput) error {
	if in.Kind != kindSFTP || in.Auth != authKey {
		return nil
	}
	waiting, err := waitingSSHKey(ctx, q, workspace)
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: 400, Code: "validation", Message: "invalid fields", Fields: httpx.FieldErrors{
			"auth": {Code: "invalid", Message: "get the public key first and install it on the server"},
		}}
	}
	if err != nil {
		return err
	}
	private, err := s.targets.keys.Open(sshKeyTable, sshKeyCol, workspace, waiting.sealed)
	in.privateKey, in.publicKey = string(private), waiting.public
	return err
}

func serverProbe(step string, err error) *ProbeError {
	code := storageReason(err)
	switch {
	case errors.Is(err, sftp.ErrHostKey):
		step = "host_key"
	case errors.Is(err, sftp.ErrAuth):
		step = "login"
	case errors.Is(err, sftp.ErrNoSFTP):
		step, code = "sftp", "no_sftp"
	case errors.Is(err, sftp.ErrAlgorithms):
		code = "algorithms"
	}
	return &ProbeError{Step: step, Code: code}
}

// probeServer does on a server everything a repository needs (S19-TGT-4) and reads its free space.
func (s *Storage) probeServer(ctx context.Context, workspace string, in TargetInput) (Probe, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	c, err := sftp.Connect(ctx, in.server(), s.servers.dialer(workspace))
	if err != nil {
		return Probe{}, serverProbe("connect", err)
	}
	defer c.Close()
	folder := path.Join(in.Path, "watchet-probe-"+strings.ToLower(rand.Text()))
	tmp, name := path.Join(folder, "upload"), path.Join(folder, "probe")
	body := []byte("watchet probe")
	remove := func(ctx context.Context) error {
		err := c.Remove(ctx, name)
		return errors.Join(err, c.Rmdir(ctx, folder))
	}
	step, err := "folder", mkdirAll(ctx, c, folder)
	if err == nil {
		step, err = "put", c.WriteFile(ctx, tmp, bytes.NewReader(body), int64(len(body)), s.clock.Now())
	}
	if err == nil {
		err = c.Rename(ctx, tmp, name)
	}
	if step == "put" && err != nil {
		err = fullOr(ctx, c, in.Path, err, int64(len(body)))
	}
	if err == nil {
		step, err = "read", readProbe(ctx, c, name, body)
	}
	if err == nil {
		found := false
		step, err = "list", c.ReadDir(ctx, folder, func(entry string, _ sftp.Info) error {
			found = found || entry == "probe"
			return nil
		})
		if err == nil && !found {
			err = errRepositoryMissing
		}
	}
	if err == nil {
		step, err = "delete", remove(ctx)
	}
	if err != nil {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), sftpCleanup)
		defer cancel()
		_ = c.Remove(clean, tmp)
		_ = remove(clean)
		return Probe{}, serverProbe(step, err)
	}
	var probe Probe
	// A server need not tell its free space (S19-SPC-1).
	if space, err := c.Space(ctx, folderOf(in.Path)); err == nil {
		probe.Free, probe.Total = &space.Free, &space.Total
	}
	return probe, nil
}

func readProbe(ctx context.Context, c *sftp.Client, name string, want []byte) error {
	file, err := c.Open(ctx, name, fullEnd)
	if err != nil {
		return err
	}
	got, err := io.ReadAll(io.LimitReader(file, int64(len(want))+1))
	if err = errors.Join(err, file.Close()); err == nil && !bytes.Equal(got, want) {
		err = errors.New("the probe came back changed")
	}
	return err
}

// LoginChange is the workspace's current server and what to probe it with before its login or host key is replaced
// (S19-TGT-7).
func (s *Storage) LoginChange(ctx context.Context, q db.Querier, workspace string, login TargetLogin) (Target, TargetInput, error) {
	targets, err := s.WorkspaceTargets(ctx, q, workspace)
	if err != nil {
		return Target{}, TargetInput{}, err
	}
	if targets.Current == nil || targets.Current.Kind != kindSFTP {
		return Target{}, TargetInput{}, ErrInvalidState
	}
	current, in, err := s.openTarget(ctx, q, targets.Current.ID)
	if err != nil {
		return current, in, err
	}
	in.HostKey = cmp.Or(login.HostKey, in.HostKey)
	if login.Auth != "" {
		in.Auth, in.Password, in.privateKey, in.publicKey = login.Auth, login.Password, "", ""
		err = s.UseWaitingKey(ctx, q, workspace, &in)
	}
	return current, in, err
}

// ReplaceTargetLoginTx stores a probed login and host key for the server id, which must still be current, and for the
// workspace's earlier targets in the same place (S19-TGT-7).
func (s *Service) ReplaceTargetLoginTx(ctx context.Context, tx *db.Tx, workspace, id string, login TargetLogin, in TargetInput, probe Probe) (Target, error) {
	current, err := readTarget(ctx, tx, id)
	if err != nil {
		return Target{}, err
	}
	if current.WorkspaceID != workspace || current.State != "active" || current.Kind != kindSFTP {
		return Target{}, ErrInvalidState
	}
	// The parts the request leaves out are those of now, not of before the probe.
	_, stored, err := s.openTarget(ctx, tx, id)
	if err != nil {
		return Target{}, err
	}
	if login.Auth == "" {
		stored.HostKey = in.HostKey
		in = stored
	} else if login.HostKey == "" {
		in.HostKey = stored.HostKey
	}
	same, err := targetsAtPlace(ctx, tx, current)
	if err != nil {
		return Target{}, err
	}
	for _, target := range same {
		sealed, err := s.targets.keys.Seal(targetTable, targetSecretCol, target.ID, []byte(in.secret()))
		if err != nil {
			return Target{}, err
		}
		if err := writeTargetLogin(ctx, tx, target.ID, in, sealed); err != nil {
			return Target{}, err
		}
	}
	if err := errors.Join(forgetUnreadable(ctx, tx, workspace), writeTargetSpace(ctx, tx, id, probe.Free, probe.Total)); err != nil {
		return Target{}, err
	}
	// The probe just used the server with this login.
	tx.AfterCommit(func() { s.servers.forget(id) })
	var changes, actions []string
	if login.Auth != "" {
		changes, actions = append(changes, "replaced the sign-in"), append(actions, "backup_target.key")
		if err := deleteUsedSSHKey(ctx, tx, workspace, in.publicKey); err != nil {
			return Target{}, err
		}
	}
	if login.HostKey != "" && login.HostKey != current.HostKey {
		changes, actions = append(changes, "accepted a new host key"), append(actions, "backup_target.host_key")
	}
	for i, action := range actions {
		if err := auditTarget(ctx, tx, current, action, ""); err != nil {
			return Target{}, err
		}
		if err := s.notifyTarget(ctx, tx, current, "backup_target_key_replaced",
			fmt.Sprintf("%s %s of %s", userName(ctx), changes[i], targetName(current))); err != nil {
			return Target{}, err
		}
	}
	return readTarget(ctx, tx, id)
}

// pruneServers cleans the trash on workspaces' servers after the hub's own; a server that fails or does not answer
// harms neither the others nor the maintenance task (S19-STO-5).
func (s *Service) pruneServers(ctx context.Context, repos []policyRecord, now time.Time, days int) {
	ctx, cancel := context.WithTimeout(ctx, pruneServersLimit)
	defer cancel()
	if err := reconcileInTurn(ctx, repos, ownBucketLimit, func(ctx context.Context, record policyRecord) error {
		return s.policy.pruneTrash(ctx, record.repo, now, days)
	}); err != nil {
		slog.WarnContext(ctx, "backup trash on SFTP servers not cleaned", "error", err)
	}
}

// checkTargetSpace reads the free space of every current server and alerts under a tenth of it (S19-SPC-1, S19-SPC-2).
// A server that does not answer keeps its last values.
func (s *Service) checkTargetSpace(ctx context.Context) error {
	servers, err := activeServers(ctx, s.db.Reader())
	if err != nil || len(servers) == 0 {
		return err
	}
	return inParallel(ctx, servers, func(ctx context.Context, target Target) error {
		space, err := s.targetSpace(ctx, target)
		var free, total *int64
		switch {
		case err == nil:
			free, total = &space.Free, &space.Total
		case errors.Is(err, sftp.ErrNoSpaceInfo):
		default:
			slog.WarnContext(ctx, "free space of a backup server not read", "target_id", target.ID, "error", err)
			return nil
		}
		return s.db.WriteLow(ctx, func(tx *db.Tx) error {
			now, err := readTarget(ctx, tx, target.ID)
			if err != nil || now.State != "active" {
				return err
			}
			if err := writeTargetSpace(ctx, tx, target.ID, free, total); err != nil {
				return err
			}
			now.FreeBytes, now.TotalBytes = free, total
			return s.alertTargetSpace(ctx, tx, now)
		})
	})
}

func (s *Service) targetSpace(ctx context.Context, target Target) (sftp.Space, error) {
	ctx, cancel := context.WithTimeout(ctx, spaceLimit)
	defer cancel()
	_, in, err := s.openTarget(ctx, s.db.Reader(), target.ID)
	if err != nil {
		return sftp.Space{}, err
	}
	c, err := s.servers.client(ctx, target.ID, target.WorkspaceID, in.server())
	var space sftp.Space
	if err == nil {
		space, err = c.Space(ctx, folderOf(target.Path))
	}
	failure := err
	if errors.Is(err, sftp.ErrNoSpaceInfo) {
		failure = nil
	}
	s.servers.note(target.ID, "space", failure, s.clock.Now())
	return space, err
}

func (s *Service) alertTargetSpace(ctx context.Context, tx *db.Tx, target Target) error {
	ws, err := workspaceLabel(ctx, tx, target.WorkspaceID)
	if err != nil {
		return err
	}
	e := alerting.Event{
		WorkspaceID: target.WorkspaceID, SourceType: "workspace", SourceID: target.WorkspaceID, SourceName: ws.name,
		Kind: targetLowAlert, Severity: alerting.Warning, URL: "/w/" + ws.slug + "/backups", At: tx.Now(),
	}
	if target.Kind != kindSFTP || target.FreeBytes == nil || *target.FreeBytes >= *target.TotalBytes/10 {
		return s.policy.alerts.Resolve(ctx, tx, e)
	}
	e.Reason = fmt.Sprintf("%s has %d of %d bytes free", targetName(target), *target.FreeBytes, *target.TotalBytes)
	return s.policy.alerts.Open(ctx, tx, e)
}
