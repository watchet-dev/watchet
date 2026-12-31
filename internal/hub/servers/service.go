package servers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/agent/release"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/windows"
	"github.com/watchet-dev/watchet/internal/installer"
	"github.com/watchet-dev/watchet/internal/redact"
)

const enrollmentTTL = 30 * time.Minute

type RevokeReason int

const (
	RevokeToken RevokeReason = iota + 1
	RevokeWorkspace
	RevokeDeleted
)

type Revoker interface {
	Revoke(serverID string, why RevokeReason)
	// TokenShared reports whether two agents use the server's token at the same time.
	TokenShared(serverID string) bool
}

type Service struct {
	db         *db.DB
	clock      clock.Clock
	alerts     *alerting.Engine
	quota      *quota.Service
	machineURL func() string
	// release is the agent release this hub installs and offers (S8-HUB-2), "" for a build without one.
	release    string
	revoker    Revoker
	pushConfig func(context.Context, string) error
	fields     []FieldSet
	columns    []string
	writable   map[string]func(string, json.RawMessage) (any, error)
	purges     []purgeHook
	tokenHooks []func(context.Context, *db.Tx, string) error
	frozen     bool
}

type purgeHook struct {
	name string
	run  func(context.Context, *db.Tx, string) error
}

//nolint:contextcheck // Tx.Context inherits the request and rejects nested writer calls from hooks.
func transactionContext(_ context.Context, tx *db.Tx) context.Context { return tx.Context() }

func New(d *db.DB, c clock.Clock, alerts *alerting.Engine, q *quota.Service, machineURL func() string, agentRelease string) *Service {
	return &Service{db: d, clock: c, alerts: alerts, quota: q, machineURL: machineURL, release: agentRelease, writable: make(map[string]func(string, json.RawMessage) (any, error))}
}

func (s *Service) Register(m *maintenance.Service) error {
	if err := errors.Join(s.quota.Register("servers", 10), s.quota.Count("servers", countServers)); err != nil {
		return err
	}
	if err := s.alerts.RegisterSource("server", s); err != nil {
		return err
	}
	return m.RegisterPurge("servers", s.PurgeWorkspace)
}

func (s *Service) SetGateway(revoker Revoker, push func(context.Context, string) error) {
	s.revoker = revoker
	s.pushConfig = push
}

func (s *Service) Freeze() { s.frozen = true }

func (s *Service) CheckSchema(ctx context.Context) error {
	if len(s.columns) == 0 {
		return nil
	}
	return checkColumns(ctx, s.db.Reader(), s.columns)
}

type Enrollment struct {
	Server     *Server `json:"server,omitempty"`
	Code       string  `json:"enroll_code"`
	InstallCmd string  `json:"install_cmd"`
	ExpiresMS  int64   `json:"enroll_expires_ms"`
}

type Enrolled struct {
	ServerID string `json:"server_id"`
	Token    string `json:"token"`
	HubURL   string `json:"hub_url"`
}

var ErrEnrollInvalid = &httpx.Error{Status: http.StatusForbidden, Code: "enroll_invalid", Message: "Enrollment code is invalid"}

func (s *Service) issue(now time.Time) (Enrollment, [32]byte, error) {
	origin := s.machineURL()
	if !installer.ValidOrigin(origin) {
		return Enrollment{}, [32]byte{}, errors.New("invalid machine URL for agent installer")
	}
	code, hash := auth.NewToken("wte_")
	install := s.updateCmd()
	if install != "" {
		install += " -s -- --hub '" + origin + "' --enroll " + code
	}
	return Enrollment{
		Code:       code,
		InstallCmd: install,
		ExpiresMS:  now.Add(enrollmentTTL).UnixMilli(),
	}, hash, nil
}

// updateCmd runs the install script of the hub's agent release (S8-HUB-3); over an installed agent it keeps the
// enrollment and the earlier --docker and --backup setup (S1-SRV-12). A build without a release has none.
func (s *Service) updateCmd() string {
	if s.release == "" {
		return ""
	}
	return "curl -fsSL '" + release.Repository + "/releases/download/v" + s.release + "/install-agent.sh' | sudo sh"
}

// repeated answers a create whose request already made a server (S0-HTTP-20). The hub keeps only the hash of the first
// code, so the server gets a new one, or none once an agent has used the first.
func (s *Service) repeated(ctx context.Context, tx *db.Tx, ws, rid string) (Enrollment, error) {
	id, err := serverByRID(ctx, tx, ws, rid)
	if err != nil {
		return Enrollment{}, err
	}
	issue, hash, err := s.issue(tx.Now())
	if err != nil {
		return Enrollment{}, err
	}
	if renewed, err := renewCode(ctx, tx, ws, id, hash, issue.ExpiresMS); err != nil {
		return Enrollment{}, err
	} else if !renewed {
		issue = Enrollment{}
	}
	item, err := s.Get(ctx, tx, ws, id)
	issue.Server = &item
	return issue, err
}

// Create stores a server and its one-time enrollment code in the caller's transaction.
func (s *Service) Create(ctx context.Context, tx *db.Tx, ws, actor, name string, tags []string, group, rid *string) (Enrollment, error) {
	if !validName(name) || !validTags(tags) {
		return Enrollment{}, badFields()
	}
	if rid != nil {
		if first, err := s.repeated(ctx, tx, ws, *rid); !errors.Is(err, db.ErrNotFound) {
			return first, err
		}
	}
	if err := groups.Require(ctx, tx, ws, group); err != nil {
		return Enrollment{}, err
	}
	count, err := countServers(ctx, tx, ws)
	if err != nil {
		return Enrollment{}, err
	}
	if err := s.quota.Check(ctx, tx, ws, "servers", count); err != nil {
		return Enrollment{}, err
	}
	issue, hash, err := s.issue(tx.Now())
	if err != nil {
		return Enrollment{}, err
	}
	id := db.NewID(s.clock)
	encoded, err := encodeTags(tags)
	if err != nil {
		return Enrollment{}, err
	}
	if err := insertServer(ctx, tx, ws, id, name, encoded, group, rid, hash, issue.ExpiresMS); err != nil {
		return Enrollment{}, err
	}
	item, err := s.Get(ctx, tx, ws, id)
	if err != nil {
		return Enrollment{}, err
	}
	if err := auditServer(ctx, tx, ws, id, actor, "server.create", nameMeta{redact.String(name)}); err != nil {
		return Enrollment{}, err
	}
	issue.Server = &item
	return issue, nil
}

// Enroll consumes one valid, unexpired code inside the server's workspace.
func (s *Service) Enroll(ctx context.Context, code, hostname string) (Enrolled, error) {
	if len(hostname) == 0 || len(hostname) > 128 || !utf8.ValidString(hostname) {
		return Enrolled{}, badFields()
	}
	if len(code) != 47 {
		return Enrolled{}, ErrEnrollInvalid
	}
	hash := auth.TokenHash(code)
	token, newHash := auth.NewToken("wta_")
	var result Enrolled
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		ws, id, err := findEnrollment(ctx, tx, hash)
		if errors.Is(err, db.ErrNotFound) {
			return ErrEnrollInvalid
		}
		if err != nil {
			return err
		}
		gen, err := consumeEnrollment(ctx, tx, ws, id, hash, newHash, token[:12])
		if errors.Is(err, db.ErrNotFound) {
			return ErrEnrollInvalid
		}
		if err != nil {
			return err
		}
		meta := struct {
			Hostname string `json:"hostname"`
			TokenGen int64  `json:"token_gen"`
		}{redact.String(hostname), gen}
		if err := auditServer(ctx, tx, ws, id, "agent:"+id, "server.enroll", meta); err != nil {
			return err
		}
		result = Enrolled{ServerID: id, Token: token, HubURL: s.machineURL()}
		return nil
	})
	if err != nil {
		return Enrolled{}, err
	}
	return result, nil
}

func (s *Service) Rotate(ctx context.Context, tx *db.Tx, ws, id, actor string) (Enrollment, error) {
	issue, hash, err := s.issue(tx.Now())
	if err != nil {
		return Enrollment{}, err
	}
	gen, err := rotateServer(ctx, tx, ws, id, hash, issue.ExpiresMS)
	if err != nil {
		return Enrollment{}, err
	}
	for _, hook := range s.tokenHooks {
		if err := hook(transactionContext(ctx, tx), tx, id); err != nil {
			return Enrollment{}, err
		}
	}
	meta := struct {
		TokenGen int64 `json:"token_gen"`
	}{gen}
	if err := auditServer(ctx, tx, ws, id, actor, "server.rotate_token", meta); err != nil {
		return Enrollment{}, err
	}
	s.revokeAfter(tx, id, RevokeToken)
	return issue, nil
}

type nameMeta struct {
	Name string `json:"name"`
}

func (s *Service) Delete(ctx context.Context, tx *db.Tx, ws, id, actor string) error {
	name, err := s.purgeServer(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	return auditServer(ctx, tx, ws, id, actor, "server.delete", nameMeta{redact.String(name)})
}

func (s *Service) purgeServer(ctx context.Context, tx *db.Tx, ws, id string) (string, error) {
	item, err := readServer(ctx, tx, ws, id, nil)
	if err != nil {
		return "", err
	}
	if err := s.alerts.ResolveAll(ctx, tx, "server", id, "server deleted"); err != nil {
		return "", err
	}
	for _, hook := range s.purges {
		if err := hook.run(transactionContext(ctx, tx), tx, id); err != nil {
			return "", fmt.Errorf("server purge %s: %w", hook.name, err)
		}
	}
	if err := deleteServer(ctx, tx, ws, id); err != nil {
		return "", err
	}
	s.revokeAfter(tx, id, RevokeDeleted)
	return item.Name, nil
}

func (s *Service) PurgeWorkspace(ctx context.Context, ws string) error {
	ids, err := IDs(ctx, s.db.Reader(), ws)
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
			_, err := s.purgeServer(ctx, tx, ws, id)
			return err
		})
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (s *Service) RegisterPurge(name string, fn func(context.Context, *db.Tx, string) error) error {
	if s.frozen || name == "" || fn == nil {
		return errors.New("invalid server purge registration")
	}
	for _, h := range s.purges {
		if h.name == name {
			return errors.New("duplicate server purge hook")
		}
	}
	s.purges = append(s.purges, purgeHook{name, fn})
	return nil
}

func (s *Service) RegisterTokenHook(fn func(context.Context, *db.Tx, string) error) error {
	if s.frozen || fn == nil {
		return errors.New("invalid server token hook")
	}
	s.tokenHooks = append(s.tokenHooks, fn)
	return nil
}

func (s *Service) revokeAfter(tx *db.Tx, id string, reason RevokeReason) {
	if s.revoker != nil {
		tx.AfterCommit(func() { s.revoker.Revoke(id, reason) })
	}
}

func Restore(ctx context.Context, tx *db.Tx, report io.Writer) error {
	have, err := db.HasTable(ctx, tx, "servers")
	if err != nil || !have {
		return err
	}
	n, err := resetRestoredServers(ctx, tx)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(report, "%d enrollment codes cleared\n", n)
	return err
}

func (s *Service) Get(ctx context.Context, q db.Querier, ws, id string) (Server, error) {
	item, err := readServer(ctx, q, ws, id, s.columns)
	if err != nil {
		return Server{}, err
	}
	cfg, err := settings.Get(ctx, q)
	if err != nil {
		return Server{}, err
	}
	setServerStatus(&item, cfg.AgentMinVersion, s.release, s.updateCmd(), s.clock.Now().UnixMilli())
	item.TokenShared = s.tokenShared(id)
	s.applyDerived(&item)
	return item, nil
}

// List returns a page of server views in workspace name and ID order.
func (s *Service) List(ctx context.Context, ws, search, name, id string, limit int) ([]Server, error) {
	q := s.db.Reader()
	cfg, err := settings.Get(ctx, q)
	if err != nil {
		return nil, err
	}
	items, err := listServers(ctx, q, ws, search, name, id, limit, s.columns)
	if err != nil {
		return nil, err
	}
	now, cmd := s.clock.Now().UnixMilli(), s.updateCmd()
	for i := range items {
		setServerStatus(&items[i], cfg.AgentMinVersion, s.release, cmd, now)
		items[i].TokenShared = s.tokenShared(items[i].ID)
		s.applyDerived(&items[i])
	}
	return items, nil
}

func (s *Service) tokenShared(id string) bool { return s.revoker != nil && s.revoker.TokenShared(id) }

func setServerStatus(item *Server, minimum, agentRelease, updateCmd string, now int64) {
	item.Outdated = outdated(item.AgentVersion, minimum)
	item.UpdateAvailable = updateAvailable(item.AgentVersion, agentRelease)
	if item.UpdateAvailable {
		item.UpdateCmd = updateCmd
	}
	item.EnrollPending = item.EnrollExpiresMS != nil && *item.EnrollExpiresMS > now
}

func (*Service) Channels(context.Context, string) ([]string, error) { return nil, nil }

func (s *Service) Exists(ctx context.Context, q db.Querier, ws, id string) (bool, error) {
	return serverExists(ctx, q, ws, id)
}

func (s *Service) MutedUntil(ctx context.Context, id string) (time.Time, error) {
	q := s.db.Reader()
	ws, err := Scope(ctx, q, id)
	if errors.Is(err, db.ErrNotFound) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	stamp, err := readMute(ctx, q, ws, id)
	if errors.Is(err, db.ErrNotFound) || err == nil && stamp == nil {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(*stamp), nil
}

// Covering names the server for maintenance windows (S20-ALR-2).
func (*Service) Covering(_ context.Context, _ db.Querier, _, id string) ([]windows.Object, error) {
	return []windows.Object{{Type: windows.Server, ID: id}}, nil
}

func auditServer(ctx context.Context, tx *db.Tx, ws, id, actor, action string, meta any) error {
	return access.Audit(ctx, tx, access.Entry{Actor: actor, Action: action, WorkspaceID: &ws, TargetType: "server", TargetID: id, Meta: meta})
}
