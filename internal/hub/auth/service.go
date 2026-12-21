package auth

import (
	"container/list"
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/mail"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

// ErrInvalidCredentials is the uniform response to a rejected sign-in.
var ErrInvalidCredentials = errors.New("invalid credentials")

// Service owns password processing, session activity, throttles and confirmations.
type Service struct {
	logins    [3]atomic.Uint64
	db        *db.DB
	clock     clock.Clock
	log       *slog.Logger
	passwords *passwords
	dummy     string
	limits    limits
	confirms  confirmations
	second    secondFactor
	keys      Sealer
	touch     *db.Batcher[sessionTouch]
	touching  sync.Map
}

// New constructs an auth service and prepares the dummy password hash.
func New(ctx context.Context, d *db.DB, c clock.Clock, log *slog.Logger) (*Service, error) {
	return newService(ctx, d, c, log, newPasswords(c, nil))
}

// NewLightHashing is New with new passwords hashed at the smallest Argon2id cost, for in-process tests that sign
// in many times. LoadConfig never selects it (app.Config.TestLightHashing).
func NewLightHashing(ctx context.Context, d *db.DB, c clock.Clock, log *slog.Logger) (*Service, error) {
	return newService(ctx, d, c, log, newLightPasswords(c))
}

func newService(ctx context.Context, d *db.DB, c clock.Clock, log *slog.Logger, p *passwords) (*Service, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{
		db: d, clock: c, log: log, passwords: p, limits: newLimits(c),
		confirms: confirmations{byHash: make(map[[32]byte]*list.Element)}, second: newSecondFactor(),
	}
	dummy, _ := NewToken("wts_")
	var err error
	s.dummy, err = s.passwords.Hash(ctx, dummy)
	if err != nil {
		return nil, err
	}
	s.initTouch()
	return s, nil
}

// HashPassword encodes a new password with the current parameters.
func (s *Service) HashPassword(ctx context.Context, password string) (string, error) {
	return s.passwords.Hash(ctx, password)
}

// VerifyCurrent checks the signed-in user's password under the confirmation and hash limits and, when it is
// right, runs then, the write that completes the request. Once the hash has run, only a completed request
// returns the reserved failure: a dropped client or a failed write costs an attempt (S0-AUTH-23).
func (s *Service) VerifyCurrent(ctx context.Context, session Session, ip netip.Addr, password, hash string, then func() error) (bool, error) {
	settle, err := s.limits.confirm(session, ip)
	if err != nil {
		return false, err
	}
	valid, _, err := s.passwords.Verify(ctx, password, hash)
	if err != nil {
		settle(aborted)
		return false, err
	}
	if err := ctx.Err(); err != nil {
		settle(failed)
		return false, err
	}
	if !valid {
		settle(failed)
		return false, nil
	}
	if err := then(); err != nil {
		settle(failed)
		return false, err
	}
	settle(succeeded)
	return true, nil
}

// NormalizeEmail returns the canonical address and whether it matches the API rules.
func NormalizeEmail(email string) (string, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) < 3 || len(email) > 254 || strings.Count(email, "@") != 1 {
		return email, false
	}
	parsed, err := mail.ParseAddress(email)
	return email, err == nil && parsed.Name == "" && parsed.Address == email
}

// SignIn checks credentials and commits both a new session and any hash upgrade.
// The optional audit function participates in the same transaction. For an account with two-factor sign-in on,
// a right password creates no session and returns a *TOTPChallenge (S18-LOG-1).
func (s *Service) SignIn(ctx context.Context, email, password string, ip netip.Addr, agent string, audit func(context.Context, *db.Tx, Session) error) (users.User, Session, string, error) {
	email, wellFormed := NormalizeEmail(email)
	settle, err := s.limits.login(ctx, email, ip)
	if err != nil {
		var limited RateLimited
		if errors.As(err, &limited) {
			s.logins[2].Add(1)
		}
		return users.User{}, Session{}, "", err
	}
	result := aborted
	defer func() { settle(result) }()
	user, err := users.ByEmail(ctx, s.db.Reader(), email)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return users.User{}, Session{}, "", err
	}
	eligible := wellFormed && err == nil && !user.Disabled
	hash := s.dummy
	if eligible {
		hash = user.PasswordHash
	}
	valid, upgrade, err := s.passwords.Verify(ctx, password, hash)
	if err != nil {
		return users.User{}, Session{}, "", err
	}
	// From here the hash has run: only a completed sign-in returns the reserved failure.
	result = failed
	if !eligible || !valid {
		s.logins[1].Add(1)
		return users.User{}, Session{}, "", ErrInvalidCredentials
	}
	newHash := ""
	if upgrade {
		newHash, err = s.HashPassword(ctx, password)
		if err != nil {
			return users.User{}, Session{}, "", err
		}
	}
	var session Session
	var token string
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		current, err := users.ByID(ctx, tx, user.ID)
		if errors.Is(err, db.ErrNotFound) || err == nil && (current.Disabled || !SamePasswordHash(current.PasswordHash, hash)) {
			return ErrInvalidCredentials
		}
		if err != nil {
			return err
		}
		user = current
		if upgrade {
			if err := users.SetPassword(ctx, tx, user.ID, newHash); err != nil {
				return err
			}
			user.PasswordHash = newHash
		}
		if user.TOTP() {
			if upgrade { // the ticket keeps the account's state after the new hash (S18-LOG-3)
				user, err = users.ByID(ctx, tx, user.ID)
			}
			return err
		}
		session, token, err = s.NewSession(ctx, tx, user.ID, ip, agent)
		if err == nil && audit != nil {
			err = audit(ctx, tx, session)
		}
		return err
	})
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			s.logins[1].Add(1)
		}
		return users.User{}, Session{}, "", err
	}
	if user.TOTP() {
		// The password counts neither as a failure nor as a sign-in: the code step settles that (S18-LOG-4).
		result = passed
		ticket, expires := s.issueTicket(user)
		return users.User{}, Session{}, "", &TOTPChallenge{Ticket: ticket, ExpiresMS: expires}
	}
	result = succeeded
	s.logins[0].Add(1)
	return user, session, token, nil
}

// SamePasswordHash checks that a credential read outside a write transaction is still current.
func SamePasswordHash(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// LoginCounts reports successful, failed and throttled login attempts.
func (s *Service) LoginCounts() (counts [3]uint64) {
	for i := range counts {
		counts[i] = s.logins[i].Load()
	}
	return counts
}

// ReportLimits writes the rejected decision counts for the auth rules.
func (s *Service) ReportLimits(counts map[string]uint64) {
	for _, limiter := range s.limits.all() {
		limiter.Report(counts)
	}
}
