package email

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

const (
	sealedTable   = "settings"
	sealedColumn  = "smtp_password"
	settingsRowID = "global"

	// Quota is the workspace limit of emails a day (S15-LIM-3).
	Quota        = "emails_day"
	defaultQuota = 100

	// Skip codes of a delivery over a limit (S15-LIM-1, S15-LIM-4).
	LimitWorkspace = "email_limit_workspace"
	LimitHub       = "email_limit_hub"
	LimitSource    = "email_limit_source"

	// hubReserve is the part of the hub's daily limit, one in that many, only the hub's own channels use (S15-LIM-5).
	hubReserve = 10
	// quietReserve is the part of a workspace's daily limit, one in that many, for objects with no email in that day.
	quietReserve = 10
)

// ErrOff is the error of a send without SMTP settings (S15-MAIL-3).
var ErrOff = errors.New("email: SMTP is not set up")

// RegisterSecrets declares the sealed SMTP password before key verification.
func RegisterSecrets(keys *secrets.Keyring) error {
	return keys.RegisterField(sealedTable, sealedColumn)
}

// Service sends emails and serves the SMTP settings.
type Service struct {
	db      *db.DB
	keys    *secrets.Keyring
	clock   clock.Clock
	quota   *quota.Service
	network Network
}

// New creates the service; register its quota before the registries freeze.
func New(d *db.DB, keys *secrets.Keyring, c clock.Clock, q *quota.Service, n Network) *Service {
	return &Service{db: d, keys: keys, clock: c, quota: q, network: n}
}

// RegisterQuota adds the workspace limit emails_day and its usage (S15-LIM-3).
func (s *Service) RegisterQuota() error {
	return errors.Join(s.quota.Register(Quota, defaultQuota), s.quota.Count(Quota, s.usage))
}

func (s *Service) usage(ctx context.Context, q db.Querier, workspaceID string) (int64, error) {
	return sent(ctx, q, &workspaceID, s.clock.Now().Add(-window))
}

// Configured reports whether the hub has SMTP settings; an email channel cannot be added without them.
func Configured(ctx context.Context, q db.Querier) (bool, error) {
	stored, err := settings.GetSMTP(ctx, q)
	return stored.Host != "", err
}

// server reads the SMTP settings with the password opened.
func (s *Service) server(ctx context.Context, q db.Querier) (Server, error) {
	stored, err := settings.GetSMTP(ctx, q)
	if err != nil {
		return Server{}, err
	}
	if stored.Host == "" {
		return Server{}, ErrOff
	}
	out := Server{
		Host: stored.Host, Port: stored.Port, Security: stored.Security, User: stored.User, From: stored.From,
	}
	if stored.Password != "" {
		password, err := s.keys.Open(sealedTable, sealedColumn, settingsRowID, stored.Password)
		if err != nil {
			return Server{}, errors.New("email: the SMTP password cannot be read, enter it again")
		}
		out.Password = string(password)
	}
	return out, nil
}

// Kind identifies the email channel type.
func (*Service) Kind() string { return "email" }

// Send emails one message to a channel's recipients within the limits (S15-MAIL-2, S15-LIM-1).
func (s *Service) Send(ctx context.Context, raw json.RawMessage, m notify.Message) error {
	c, err := Parse(raw)
	if err != nil {
		return errors.New("email: the channel settings cannot be read")
	}
	server, err := s.server(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	var scope *string
	if id, ok := notify.Workspace(ctx); ok {
		scope = &id
	}
	reservation, err := s.reserveFor(ctx, scope, m, len(c.To))
	if err != nil {
		return err
	}
	note := ""
	msg, err := Compose(server.From, c.To, m, s.clock.Now())
	if err == nil {
		note, err = server.deliver(ctx, s.network, c.To, msg)
	}
	if err != nil && reservation != "" {
		// Nothing was accepted: the attempt does not count (S15-LIM-2).
		return errors.Join(err, s.release(context.WithoutCancel(ctx), reservation))
	}
	if err == nil && note != "" {
		return &notify.Note{Text: note}
	}
	return err
}

// directReserveWait bounds how long the message about a failing database waits for that database.
const directReserveWait = 3 * time.Second

// reserveFor is reserve, except that the message about a failing database goes out without a reservation when the
// database takes none: at most one an hour does (S1-ENG-18). Limits still hold when they can be read.
func (s *Service) reserveFor(ctx context.Context, workspaceID *string, m notify.Message, recipients int) (string, error) {
	if !notify.Direct(ctx) {
		return s.reserve(ctx, workspaceID, m, recipients)
	}
	waitCtx, cancel := clock.WithTimeout(ctx, clock.Real(), directReserveWait)
	defer cancel()
	id, err := s.reserve(waitCtx, workspaceID, m, recipients)
	var skip *notify.Skip
	if err != nil && !errors.As(err, &skip) {
		return "", ctx.Err()
	}
	return id, err
}

// reserve counts an attempt against the limits before the hub connects (S15-LIM-1). The single writer makes the
// check and the insert one step, so concurrent sends cannot pass a limit together.
func (s *Service) reserve(ctx context.Context, workspaceID *string, m notify.Message, recipients int) (string, error) {
	id := db.NewID(s.clock)
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		since := tx.Now().Add(-window)
		if err := pruneSends(ctx, tx, since); err != nil {
			return err
		}
		stored, err := settings.GetSMTP(ctx, tx)
		if err != nil {
			return err
		}
		hub, err := sent(ctx, tx, nil, since)
		if err != nil {
			return err
		}
		if hub+int64(recipients) > int64(stored.DailyLimit) {
			return &notify.Skip{Code: LimitHub}
		}
		if workspaceID != nil {
			if err := s.checkWorkspace(ctx, tx, *workspaceID, m, int64(recipients), int64(stored.DailyLimit), since); err != nil {
				return err
			}
		}
		return insertSend(ctx, tx, id, workspaceID, m.ShareKey(), recipients)
	})
	return id, err
}

// checkWorkspace refuses an email of a workspace that would take the hub's reserve (S15-LIM-5), pass the
// workspace's limit, or be about an object that used up half of that limit already (S15-LIM-4). The end of an incident
// the channel was told about may pass that half: the last email must not say that the object is still down.
func (s *Service) checkWorkspace(
	ctx context.Context, tx *db.Tx, id string, m notify.Message, recipients, hubLimit int64, since time.Time,
) error {
	shared, err := sentByWorkspaces(ctx, tx, since)
	if err != nil {
		return err
	}
	if shared+recipients > hubLimit-hubLimit/hubReserve {
		return &notify.Skip{Code: LimitHub}
	}
	limit, err := s.quota.Limit(ctx, tx, id, Quota)
	if err != nil {
		return err
	}
	used, err := sent(ctx, tx, &id, since)
	if err != nil {
		return err
	}
	var about int64
	source := m.ShareKey()
	if source != "" {
		if about, err = sentAbout(ctx, tx, id, source, since); err != nil {
			return err
		}
	}
	room := int64(limit)
	if source == "" || about > 0 {
		// The rest is for objects without an email yet, or a few noisy ones would silence them (S15-LIM-6).
		room -= room / quietReserve
	}
	if used+recipients > room {
		return &notify.Skip{Code: LimitWorkspace}
	}
	if about == 0 || 2*about < int64(limit) {
		return nil
	}
	if m.Event == "resolved" {
		if told, err := announced(ctx, tx, m.Fields["delivery_id"]); err != nil || told {
			return err
		}
	}
	return &notify.Skip{Code: LimitSource}
}

func (s *Service) release(ctx context.Context, id string) error {
	return s.db.Write(ctx, func(tx *db.Tx) error { return deleteSend(ctx, tx, id) })
}
