package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

// plainKeys stands in for the keyring: it marks the value as sealed and keeps it readable.
type plainKeys struct{}

func (plainKeys) Seal(_, _, _ string, plain []byte) (string, error) {
	return "sealed:" + base64.StdEncoding.EncodeToString(plain), nil
}

func (plainKeys) Open(_, _, _, envelope string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.TrimPrefix(envelope, "sealed:"))
}

func TestS18_OTP_1_CodesWindowAndReplay(t *testing.T) {
	t.Parallel()
	// RFC 6238, appendix B, SHA-1 secret; the six-digit codes are the last six digits of the eight given there.
	secret := []byte("12345678901234567890")
	for _, tc := range []struct {
		unix int64
		code string
	}{{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"}, {1234567890, "005924"}, {2000000000, "279037"}} {
		if got := TOTPCode(secret, TOTPStep(time.Unix(tc.unix, 0))); got != tc.code {
			t.Fatalf("code at %d: %s, want %s", tc.unix, got, tc.code)
		}
	}
	now := time.Unix(1_700_000_000, 0)
	step := TOTPStep(now)
	for offset, accepted := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		got, ok := matchTOTP(secret, TOTPCode(secret, step+offset), now, 0)
		if ok != accepted || ok && got != step+offset {
			t.Fatalf("step %+d: accepted %t at %d", offset, ok, got)
		}
	}
	if _, ok := matchTOTP(secret, TOTPCode(secret, step), now, step); ok {
		t.Fatal("a code of the last accepted step was accepted again")
	}
	if _, ok := matchTOTP(secret, TOTPCode(secret, step-1), now, step); ok {
		t.Fatal("a code of a step before the last accepted one was accepted")
	}
	if _, ok := matchTOTP(secret, " "+TOTPCode(secret, step)[:3]+" "+TOTPCode(secret, step)[3:], now, 0); !ok {
		t.Fatal("spaces in a code were not ignored")
	}
	uri := TOTPURI("user@test.local", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/Watchet:user@test.local?") || !strings.Contains(uri, "secret="+EncodeTOTPSecret(secret)) ||
		!strings.Contains(uri, "issuer=Watchet") || strings.Contains(EncodeTOTPSecret(secret), "=") {
		t.Fatalf("otpauth URI: %s", uri)
	}
	if len(NewTOTPSecret()) != 20 {
		t.Fatal("secret is not 20 bytes")
	}
}

func TestS18_OTP_2_RecoveryCodes(t *testing.T) {
	t.Parallel()
	codes, hashes := newRecoveryCodes([]byte("key"), "user")
	format := regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{5}-[0-9a-hjkmnp-tv-z]{5}$`)
	seen := make(map[string]bool)
	for i, code := range codes {
		if !format.MatchString(code) || seen[code] {
			t.Fatalf("code %q repeated or malformed", code)
		}
		seen[code] = true
		hash, ok := recoveryHash([]byte("key"), "user", code)
		if !ok || hash != hashes[i] {
			t.Fatal("stored hash does not match the code")
		}
		typed := strings.ToUpper(strings.ReplaceAll(code, "-", " "))
		typed = strings.NewReplacer("0", "O", "1", "l").Replace(typed)
		if again, ok := recoveryHash([]byte("key"), "user", typed); !ok || again != hash {
			t.Fatalf("typed form %q not normalized", typed)
		}
		if other, _ := recoveryHash([]byte("key"), "other", code); other == hash {
			t.Fatal("the hash does not depend on the user")
		}
		if strings.Contains(string(hash[:]), code) {
			t.Fatal("the code is stored in clear")
		}
	}
	if len(codes) != 10 {
		t.Fatalf("%d codes", len(codes))
	}
	for _, bad := range []string{"", "12345", "abcde-fghi!", "abcde-fghjkm"} {
		if _, ok := recoveryHash([]byte("key"), "user", bad); ok {
			t.Fatalf("%q accepted as a recovery code", bad)
		}
	}
}

type totpFixture struct {
	s      *Service
	d      *db.DB
	f      *clock.Fake
	secret []byte
	codes  []string
}

func newTOTPFixture(t *testing.T) *totpFixture {
	t.Helper()
	s, d, f := authFixture(t, func(_ context.Context, password string, _ []byte, _ parameters) ([]byte, error) {
		hash := TokenHash(password)
		return hash[:], nil
	})
	s.UseKeys(plainKeys{})
	hash, err := s.HashPassword(t.Context(), fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, d, hash)
	session := Session{ID: "enrolment", UserID: "user"}
	secret, _ := s.BeginTOTP(session)
	fx := &totpFixture{s: s, d: d, f: f, secret: secret}
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		fx.codes, _, err = s.EnableTOTP(tx.Context(), tx, session, fx.code())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.Advance(30 * time.Second)
	return fx
}

func (fx *totpFixture) code() string { return TOTPCode(fx.secret, TOTPStep(fx.f.Now())) }

func (fx *totpFixture) password(t *testing.T, ip netip.Addr) string {
	t.Helper()
	_, _, _, err := fx.s.SignIn(t.Context(), "user@test.local", fixturePassword, ip, "", nil)
	var challenge *TOTPChallenge
	if !errors.As(err, &challenge) || !strings.HasPrefix(challenge.Ticket, "wtt_") {
		t.Fatalf("password step: %v", err)
	}
	return challenge.Ticket
}

func (fx *totpFixture) sessions(t *testing.T) int {
	t.Helper()
	var n int
	if err := fx.d.Reader().QueryRowContext(t.Context(), "SELECT count(*) FROM sessions").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (fx *totpFixture) signInCode(t *testing.T, ticket, code string) error {
	t.Helper()
	_, _, _, err := fx.s.SignInCode(t.Context(), ticket, code, testAddr, "", nil)
	return err
}

func TestS18_LOG_1_S18_LOG_2_S18_OTP_1_CodeStep(t *testing.T) {
	t.Parallel()
	fx := newTOTPFixture(t)
	if _, _, _, err := fx.s.SignIn(t.Context(), "user@test.local", "wrong", testAddr, "", nil); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	ticket := fx.password(t, testAddr)
	if fx.sessions(t) != 0 {
		t.Fatal("the password step created a session")
	}
	if err := fx.signInCode(t, ticket, "000000"); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("wrong code: %v", err)
	}
	code := fx.code()
	var factor SecondFactor
	_, session, token, err := fx.s.SignInCode(t.Context(), ticket, code, testAddr, "agent",
		func(_ context.Context, _ *db.Tx, _ Session, f SecondFactor) error { factor = f; return nil })
	if err != nil || token == "" || session.UserID != "user" || factor.Method != "totp" || fx.sessions(t) != 1 {
		t.Fatalf("right code: %v, %+v", err, factor)
	}
	if err := fx.signInCode(t, ticket, code); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("a used ticket: %v", err)
	}
	// S18-OTP-1: the same code with a new ticket in the same step is refused.
	if err := fx.signInCode(t, fx.password(t, testAddr), code); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("a used code: %v", err)
	}
	ticket = fx.password(t, testAddr)
	_, _, _, err = fx.s.SignInCode(t.Context(), ticket, strings.ToUpper(fx.codes[3]), testAddr, "",
		func(_ context.Context, _ *db.Tx, _ Session, f SecondFactor) error { factor = f; return nil })
	if err != nil || factor.Method != "recovery_code" || factor.Left == nil || *factor.Left != 9 {
		t.Fatalf("recovery code: %v, %+v", err, factor)
	}
	if err := fx.signInCode(t, fx.password(t, testAddr), fx.codes[3]); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("a used recovery code: %v", err)
	}
	if err := fx.d.Write(t.Context(), func(tx *db.Tx) error {
		return fx.s.CheckCode(tx.Context(), tx, "user", fx.codes[4], false)
	}); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("a recovery code in a confirmation: %v", err)
	}
}

func TestS18_LOG_3_TicketLife(t *testing.T) {
	t.Parallel()
	fx := newTOTPFixture(t)
	ticket := fx.password(t, testAddr)
	fx.f.Advance(5 * time.Minute)
	if err := fx.signInCode(t, ticket, fx.code()); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("expired ticket: %v", err)
	}
	ticket = fx.password(t, testAddr)
	for i := range 5 {
		other := netip.AddrFrom4([4]byte{192, 0, 2, byte(20 + i)})
		if _, _, _, err := fx.s.SignInCode(t.Context(), ticket, "000000", other, "", nil); !errors.Is(err, ErrCodeInvalid) {
			t.Fatalf("wrong code %d: %v", i, err)
		}
	}
	if err := fx.signInCode(t, ticket, fx.code()); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("ticket after five wrong codes: %v", err)
	}
	for name, change := range map[string]func(*db.Tx) error{
		"password": func(tx *db.Tx) error { return users.SetPassword(tx.Context(), tx, "user", "$argon2id$changed") },
		"disabled": func(tx *db.Tx) error { return users.SetDisabled(tx.Context(), tx, "user", true) },
		"disabled and enabled again": func(tx *db.Tx) error {
			if err := users.SetDisabled(tx.Context(), tx, "user", true); err != nil {
				return err
			}
			return users.SetDisabled(tx.Context(), tx, "user", false)
		},
		"totp off":     func(tx *db.Tx) error { _, _, err := fx.s.DisableTOTP(tx.Context(), tx, "user", ""); return err },
		"totp reset":   func(tx *db.Tx) error { _, _, err := ResetTOTP(tx.Context(), tx, "user"); return err },
		"profile edit": func(tx *db.Tx) error { return users.SetProfile(tx.Context(), tx, "user", "Renamed", "UTC", "en") },
	} {
		fx := newTOTPFixture(t)
		ticket := fx.password(t, testAddr)
		if err := fx.d.Write(t.Context(), change); err != nil {
			t.Fatal(err)
		}
		if err := fx.signInCode(t, ticket, fx.code()); !errors.Is(err, ErrTicketInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// A password hash upgraded at the password step is part of the ticket: the code step still signs in.
func TestS18_LOG_3_TicketSurvivesTheHashUpgrade(t *testing.T) {
	t.Parallel()
	s, d, f := authFixture(t, nil)
	s.UseKeys(plainKeys{})
	old, err := s.passwords.encode(t.Context(), fixturePassword, parameters{memory: 32, passes: 1, threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, d, old)
	session := Session{ID: "enrolment", UserID: "user"}
	secret, _ := s.BeginTOTP(session)
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, _, err := s.EnableTOTP(tx.Context(), tx, session, TOTPCode(secret, TOTPStep(f.Now())))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.Advance(time.Minute)
	_, _, _, err = s.SignIn(t.Context(), "user@test.local", fixturePassword, testAddr, "", nil)
	var challenge *TOTPChallenge
	if !errors.As(err, &challenge) {
		t.Fatalf("password step: %v", err)
	}
	if u, err := users.ByID(t.Context(), d.Reader(), "user"); err != nil || u.PasswordHash == old {
		t.Fatalf("the hash was not upgraded: %v", err)
	}
	if _, _, _, err := s.SignInCode(t.Context(), challenge.Ticket, TOTPCode(secret, TOTPStep(f.Now())), testAddr, "", nil); err != nil {
		t.Fatalf("code step after the upgrade: %v", err)
	}
}

// A ticket serves one request at a time: a second one while the first is inside its write cannot turn the same
// ticket into a second session with another recovery code.
func TestS18_LOG_3_TicketServesOneRequestAtATime(t *testing.T) {
	t.Parallel()
	fx := newTOTPFixture(t)
	ticket := fx.password(t, testAddr)
	second := make(chan error, 1)
	_, _, _, err := fx.s.SignInCode(t.Context(), ticket, fx.codes[0], testAddr, "",
		func(ctx context.Context, _ *db.Tx, _ Session, _ SecondFactor) error {
			go func() {
				_, _, _, err := fx.s.SignInCode(context.WithoutCancel(ctx), ticket, fx.codes[1], testAddr, "", nil)
				second <- err
			}()
			select {
			case err := <-second:
				second <- err
			case <-time.After(time.Second):
			}
			return nil
		})
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	if err := <-second; !errors.Is(err, ErrTicketInvalid) || fx.sessions(t) != 1 {
		t.Fatalf("second request on the same ticket: %v, %d sessions", err, fx.sessions(t))
	}
}

// Pending tickets are bounded in memory, yet one account signing in over and over cannot push out the ticket of
// another account waiting at its code step.
func TestS18_LOG_3_TicketsOfOneAccountDoNotCrowdOutOthers(t *testing.T) {
	t.Parallel()
	fx := newTOTPFixture(t)
	ticket := fx.password(t, testAddr)
	for range 20 * secondFactorCap {
		fx.s.issueTicket(users.User{NewUser: users.NewUser{ID: "other", Email: "other@test.local"}, TOTPSince: 1})
	}
	if err := fx.signInCode(t, ticket, fx.code()); err != nil {
		t.Fatalf("the waiting ticket: %v", err)
	}
}

func TestS18_LOG_4_CodeStepThrottledAsSignIn(t *testing.T) {
	t.Parallel()
	fx := newTOTPFixture(t)
	// Four wrong passwords, then the right one: the password step clears none of them.
	for range 4 {
		if _, _, _, err := fx.s.SignIn(t.Context(), "user@test.local", "wrong", testAddr, "", nil); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	ticket := fx.password(t, testAddr)
	if err := fx.signInCode(t, ticket, "000000"); !errors.Is(err, ErrCodeInvalid) {
		t.Fatal(err)
	}
	var limited RateLimited
	if err := fx.signInCode(t, ticket, fx.code()); !errors.As(err, &limited) {
		t.Fatalf("sixth failure for the pair: %v", err)
	}
	if _, _, _, err := fx.s.SignIn(t.Context(), "user@test.local", fixturePassword, testAddr, "", nil); !errors.As(err, &limited) {
		t.Fatalf("password step after five failures: %v", err)
	}
	// A right code clears the pair as a sign-in does; the account is never locked from another address.
	other := netip.MustParseAddr("198.51.100.7")
	ticket = fx.password(t, other)
	if _, _, _, err := fx.s.SignInCode(t.Context(), ticket, fx.code(), other, "", nil); err != nil {
		t.Fatalf("another address: %v", err)
	}
	if counts := fx.s.LoginCounts(); counts[0] != 1 || counts[1] != 5 {
		t.Fatalf("login counts: %v", counts)
	}
}

// Whoever knows the password may not try codes from ever new addresses: the wrong codes of one account have a budget.
func TestS18_LOG_5_WrongCodesPerAccount(t *testing.T) {
	t.Parallel()
	fx := newTOTPFixture(t)
	n := 0
	address := func() netip.Addr { n++; return netip.AddrFrom4([4]byte{198, 18, byte(n >> 8), byte(n)}) }
	// The clock moves only while an attempt waits in the login_email delay, one step for each wait: on a slow machine a
	// step more for every millisecond would give the budget its codes back.
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		for ctx.Err() == nil {
			if fx.f.Waiters() > 0 {
				fx.f.Advance(2 * time.Second)
				for deadline := time.Now().Add(time.Second); fx.f.Waiters() > 0 && time.Now().Before(deadline); {
					time.Sleep(time.Millisecond)
				}
			}
			time.Sleep(time.Millisecond)
		}
	}()
	attempt := func(code func() string) error {
		ticket := fx.password(t, address())
		_, _, _, err := fx.s.SignInCode(t.Context(), ticket, code(), address(), "", nil)
		return err
	}
	wrong := func() string {
		for _, code := range []string{"000000", "111111", "222222", "333333"} {
			if _, ok := matchTOTP(fx.secret, code, fx.f.Now(), 0); !ok {
				return code
			}
		}
		panic("unreachable")
	}
	for i := range 20 {
		if err := attempt(wrong); !errors.Is(err, ErrCodeInvalid) {
			t.Fatalf("wrong code %d: %v", i, err)
		}
	}
	var limited RateLimited
	for range 3 {
		if err := attempt(fx.code); !errors.As(err, &limited) || limited.RetryAfter <= 0 || limited.RetryAfter > 3*time.Minute {
			t.Fatalf("code after 20 wrong ones: %v", err)
		}
	}
	if err := attempt(func() string { return fx.codes[0] }); err != nil {
		t.Fatalf("a recovery code while authenticator codes are refused: %v", err)
	}
	fx.f.Advance(3 * time.Minute)
	if err := attempt(fx.code); err != nil {
		t.Fatalf("the right code after the wait: %v", err)
	}
	if err := attempt(wrong); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("a right code spent the budget: %v", err)
	}
}
