package auth

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

// Second-factor errors (Stage 18).
var (
	ErrCodeInvalid   = errors.New("invalid code")
	ErrTicketInvalid = errors.New("invalid sign-in ticket")
	ErrSetupExpired  = errors.New("two-factor setup expired")
	ErrTOTPEnabled   = errors.New("two-factor sign-in is on")
	ErrTOTPDisabled  = errors.New("two-factor sign-in is off")
)

const (
	totpField       = "totp_secret"
	ticketLife      = 5 * time.Minute
	ticketTries     = 5
	enrolmentLife   = 10 * time.Minute
	enrolmentTries  = 10
	secondFactorCap = 1000
	// ticketsPerUser bounds one account's pending sign-ins, so that it cannot crowd out the tickets of others.
	ticketsPerUser = 5
)

// Sealer seals and opens the TOTP secret with the hub key (secrets.Keyring).
type Sealer interface {
	Seal(table, column, row string, plain []byte) (string, error)
	Open(table, column, row, envelope string) ([]byte, error)
}

// SealedField names the keyring field that holds TOTP secrets, for registration.
func SealedField() (table, column string) { return "users", totpField }

// RegisterSecrets declares the encrypted fields of two-factor sign-in.
func RegisterSecrets(keys *secrets.Keyring) error {
	if err := keys.RegisterField(SealedField()); err != nil {
		return err
	}
	return keys.RegisterField(settingsTable, recoveryKeyField)
}

// UseKeys supplies the keyring before the hub serves requests.
func (s *Service) UseKeys(k Sealer) { s.keys = k }

// TOTPChallenge is the answer to a right password for an account with two-factor sign-in on: no session yet, a
// ticket for the code step (S18-LOG-1).
type TOTPChallenge struct {
	Ticket    string
	ExpiresMS int64
}

func (*TOTPChallenge) Error() string { return "two-factor code required" }

type ticket struct {
	userID, email, passwordHash string
	totpSince                   int64
	// updated is the account's users.updated when the password was right: any later change to the account (disabled,
	// enabled again, a new password, two-factor sign-in reset) makes the ticket invalid (S18-LOG-3).
	updated int64
	expires time.Time
	wrong   int
	// busy while a request works on the ticket: one request at a time, so it serves a single sign-in.
	busy bool
}

func ticketExpiry(t *ticket) time.Time { return t.expires }

type enrolment struct {
	userID  string
	secret  []byte
	expires time.Time
	wrong   int
}

type secondFactor struct {
	mu         sync.Mutex
	tickets    map[[32]byte]*ticket
	enrolments map[string]*enrolment
}

func newSecondFactor() secondFactor {
	return secondFactor{tickets: make(map[[32]byte]*ticket), enrolments: make(map[string]*enrolment)}
}

// prune drops expired entries and, while the map is still full, the one closest to expiry, so the maps stay
// bounded.
func prune[K comparable, V any](m map[K]V, now time.Time, expires func(V) time.Time) {
	if len(m) < secondFactorCap {
		return
	}
	for k, v := range m {
		if !now.Before(expires(v)) {
			delete(m, k)
		}
	}
	for len(m) >= secondFactorCap {
		dropOldest(m, func(V) bool { return true }, expires)
	}
}

// dropOldest deletes the matching entry closest to expiry.
func dropOldest[K comparable, V any](m map[K]V, match func(V) bool, expires func(V) time.Time) {
	var oldest K
	var at time.Time
	found := false
	for k, v := range m {
		if match(v) && (!found || expires(v).Before(at)) {
			oldest, at, found = k, expires(v), true
		}
	}
	if found {
		delete(m, oldest)
	}
}

func (s *Service) issueTicket(u users.User) (string, int64) {
	token, hash := NewToken("wtt_")
	f := &s.second
	f.mu.Lock()
	defer f.mu.Unlock()
	now := s.clock.Now()
	prune(f.tickets, now, ticketExpiry)
	mine := func(t *ticket) bool { return t.userID == u.ID }
	pending := 0
	for _, t := range f.tickets {
		if mine(t) {
			pending++
		}
	}
	for ; pending >= ticketsPerUser; pending-- {
		dropOldest(f.tickets, mine, ticketExpiry)
	}
	t := &ticket{
		userID: u.ID, email: u.Email, passwordHash: u.PasswordHash, totpSince: u.TOTPSince, updated: u.Updated,
		expires: now.Add(ticketLife),
	}
	f.tickets[hash] = t
	return token, t.expires.UnixMilli()
}

// claimTicket returns a copy of a live ticket that no other request is working on, and marks it busy until
// settleTicket.
func (s *Service) claimTicket(token string) (ticket, bool) {
	f := &s.second
	f.mu.Lock()
	defer f.mu.Unlock()
	hash := TokenHash(token)
	t := f.tickets[hash]
	if t == nil || t.busy {
		return ticket{}, false
	}
	if !s.clock.Now().Before(t.expires) {
		delete(f.tickets, hash)
		return ticket{}, false
	}
	t.busy = true
	return *t, true
}

// ticketOutcome is what a request did with its claimed ticket.
type ticketOutcome int

const (
	ticketReleased ticketOutcome = iota // nothing decided (throttled, an internal error): the ticket stays as it was
	ticketWrong                         // a wrong code: the ticket stays until its last try
	ticketSpent                         // signed in, or the ticket stopped being valid
)

func (s *Service) settleTicket(token string, outcome ticketOutcome) {
	f := &s.second
	f.mu.Lock()
	defer f.mu.Unlock()
	hash := TokenHash(token)
	t := f.tickets[hash]
	if t == nil {
		return
	}
	t.busy = false
	switch outcome {
	case ticketReleased:
		return
	case ticketWrong:
		if t.wrong++; t.wrong < ticketTries {
			return
		}
	}
	delete(f.tickets, hash)
}

// SecondFactor describes the code that completed a sign-in, for its audit row.
type SecondFactor struct {
	Method string `json:"method"`
	Left   *int   `json:"recovery_codes_left,omitempty"`
}

// SignInCode completes a sign-in with a ticket and an authenticator or recovery code (S18-LOG-2). The code step
// is throttled as a sign-in (S18-LOG-4) and per account (S18-LOG-5). The optional audit function runs in the session's
// transaction.
func (s *Service) SignInCode(ctx context.Context, token, code string, ip netip.Addr, agent string,
	audit func(context.Context, *db.Tx, Session, SecondFactor) error,
) (users.User, Session, string, error) {
	t, ok := s.claimTicket(token)
	if !ok {
		return users.User{}, Session{}, "", ErrTicketInvalid
	}
	outcome := ticketReleased
	defer func() { s.settleTicket(token, outcome) }()
	_, authenticator := totpDigits(code)
	settle, err := s.limits.code(ctx, t.email, t.userID, ip, authenticator)
	if err != nil {
		var limited RateLimited
		if errors.As(err, &limited) {
			s.logins[2].Add(1)
		}
		return users.User{}, Session{}, "", err
	}
	result := aborted
	defer func() { settle(result) }()
	var user users.User
	var session Session
	var sessionToken string
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		current, err := users.ByID(ctx, tx, t.userID)
		if errors.Is(err, db.ErrNotFound) || err == nil && (current.Disabled || current.TOTPSince != t.totpSince ||
			current.Updated != t.updated || !SamePasswordHash(current.PasswordHash, t.passwordHash)) {
			return ErrTicketInvalid
		}
		if err != nil {
			return err
		}
		factor, err := s.acceptCode(ctx, tx, current.ID, code, true)
		if err != nil {
			return err
		}
		user = current
		session, sessionToken, err = s.NewSession(ctx, tx, user.ID, ip, agent)
		if err == nil && audit != nil {
			err = audit(ctx, tx, session, factor)
		}
		return err
	})
	switch {
	case errors.Is(err, ErrTicketInvalid):
		outcome = ticketSpent
		return users.User{}, Session{}, "", err
	case errors.Is(err, ErrCodeInvalid):
		result = failed
		s.logins[1].Add(1)
		outcome = ticketWrong
		return users.User{}, Session{}, "", err
	case err != nil:
		return users.User{}, Session{}, "", err
	}
	result = succeeded
	s.logins[0].Add(1)
	outcome = ticketSpent
	return user, session, sessionToken, nil
}

// acceptCode checks an authenticator code, or with recovery also a recovery code, and spends it.
func (s *Service) acceptCode(ctx context.Context, tx *db.Tx, userID, code string, recovery bool) (SecondFactor, error) {
	row, err := loadTOTP(ctx, tx, userID)
	if errors.Is(err, db.ErrNotFound) {
		return SecondFactor{}, ErrTOTPDisabled
	}
	if err != nil {
		return SecondFactor{}, err
	}
	if _, digits := totpDigits(code); digits || !recovery {
		secret, err := s.openSecret(userID, row.sealed)
		if err != nil {
			return SecondFactor{}, err
		}
		step, ok := matchTOTP(secret, code, tx.Now(), row.step)
		clear(secret)
		if !ok {
			return SecondFactor{}, ErrCodeInvalid
		}
		return SecondFactor{Method: "totp"}, spent(advanceTOTPStep(ctx, tx, userID, step))
	}
	key, err := s.recoveryKey(ctx, tx)
	if err != nil {
		return SecondFactor{}, err
	}
	hash, ok := recoveryHash(key, userID, code)
	if !ok {
		return SecondFactor{}, ErrCodeInvalid
	}
	if err := spent(useRecoveryCode(ctx, tx, userID, hash)); err != nil {
		return SecondFactor{}, err
	}
	left, err := RecoveryCodesLeft(ctx, tx, userID)
	return SecondFactor{Method: "recovery_code", Left: &left}, err
}

// spent turns a code that another request spent first into ErrCodeInvalid.
func spent(ok bool, err error) error {
	if err == nil && !ok {
		return ErrCodeInvalid
	}
	return err
}

func (s *Service) openSecret(userID, sealed string) ([]byte, error) {
	if s.keys == nil {
		return nil, errors.New("keyring not configured")
	}
	table, column := SealedField()
	return s.keys.Open(table, column, userID, sealed)
}

// CheckCode spends an authenticator code of a user with two-factor sign-in on, for a confirmation (S18-CNF-1).
// A recovery code counts only with recovery, which turning TOTP off uses after a lost phone (S18-ENR-3).
func (s *Service) CheckCode(ctx context.Context, tx *db.Tx, userID, code string, recovery bool) error {
	_, err := s.acceptCode(ctx, tx, userID, code, recovery)
	return err
}

// BeginTOTP starts an enrolment bound to the session and returns its new secret (S18-ENR-1).
func (s *Service) BeginTOTP(session Session) ([]byte, int64) {
	secret := NewTOTPSecret()
	f := &s.second
	f.mu.Lock()
	defer f.mu.Unlock()
	now := s.clock.Now()
	prune(f.enrolments, now, func(e *enrolment) time.Time { return e.expires })
	e := &enrolment{userID: session.UserID, secret: secret, expires: now.Add(enrolmentLife)}
	f.enrolments[session.ID] = e
	return secret, e.expires.UnixMilli()
}

// pendingSecret returns the session's enrolment secret.
func (s *Service) pendingSecret(session Session) ([]byte, bool) {
	f := &s.second
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.enrolments[session.ID]
	if e == nil || e.userID != session.UserID || !s.clock.Now().Before(e.expires) {
		delete(f.enrolments, session.ID)
		return nil, false
	}
	return e.secret, true
}

func (s *Service) settleEnrolment(session Session, ok bool) {
	f := &s.second
	f.mu.Lock()
	defer f.mu.Unlock()
	if e := f.enrolments[session.ID]; e != nil && !ok {
		e.wrong++
		if e.wrong < enrolmentTries {
			return
		}
	}
	delete(f.enrolments, session.ID)
}

// EnableTOTP checks a code of the session's pending secret and turns two-factor sign-in on in tx, returning the
// recovery codes to show once (S18-ENR-2). It ends the user's other sessions and reports how many.
func (s *Service) EnableTOTP(ctx context.Context, tx *db.Tx, session Session, code string) ([]string, int64, error) {
	secret, ok := s.pendingSecret(session)
	if !ok {
		return nil, 0, ErrSetupExpired
	}
	step, ok := matchTOTP(secret, code, tx.Now(), 0)
	if !ok {
		s.settleEnrolment(session, false)
		return nil, 0, ErrCodeInvalid
	}
	if s.keys == nil {
		return nil, 0, errors.New("keyring not configured")
	}
	table, column := SealedField()
	sealed, err := s.keys.Seal(table, column, session.UserID, secret)
	if err != nil {
		return nil, 0, err
	}
	key, err := s.recoveryKey(ctx, tx)
	if err != nil {
		return nil, 0, err
	}
	codes, hashes := newRecoveryCodes(key, session.UserID)
	if err := storeTOTP(ctx, tx, session.UserID, sealed, step, hashes); errors.Is(err, db.ErrNotFound) {
		return nil, 0, ErrTOTPEnabled
	} else if err != nil {
		return nil, 0, err
	}
	n, err := s.RevokeAll(ctx, tx, session.UserID, session.ID)
	if err != nil {
		return nil, 0, err
	}
	tx.AfterCommit(func() { s.settleEnrolment(session, true) })
	return codes, n, nil
}

// DisableTOTP turns two-factor sign-in off in tx and ends the user's sessions other than except (all of them when
// except is empty); false when it was off (S18-ENR-3, S18-RST-1).
func (s *Service) DisableTOTP(ctx context.Context, tx *db.Tx, userID, except string) (bool, int64, error) {
	changed, err := clearTOTP(ctx, tx, userID)
	if err != nil || !changed {
		return false, 0, err
	}
	n, err := s.RevokeAll(ctx, tx, userID, except)
	return true, n, err
}

// NewRecoveryCodes replaces a user's recovery codes in tx and returns the new ones (S18-ENR-4).
func (s *Service) NewRecoveryCodes(ctx context.Context, tx *db.Tx, userID string) ([]string, error) {
	if _, err := loadTOTP(ctx, tx, userID); errors.Is(err, db.ErrNotFound) {
		return nil, ErrTOTPDisabled
	} else if err != nil {
		return nil, err
	}
	key, err := s.recoveryKey(ctx, tx)
	if err != nil {
		return nil, err
	}
	codes, hashes := newRecoveryCodes(key, userID)
	return codes, replaceRecoveryCodes(ctx, tx, userID, hashes)
}

// ResetTOTP turns a user's two-factor sign-in off from the CLI and revokes every session; false when it was off
// (S18-RST-2).
func ResetTOTP(ctx context.Context, tx *db.Tx, userID string) (bool, int64, error) {
	changed, err := clearTOTP(ctx, tx, userID)
	if err != nil || !changed {
		return false, 0, err
	}
	n, err := RevokeUserSessions(ctx, tx, userID)
	return true, n, err
}
