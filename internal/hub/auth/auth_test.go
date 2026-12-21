package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

const fixturePassword = "fixture password"

func TestS0_TOK_1_Tokens(t *testing.T) {
	t.Parallel()
	pattern := regexp.MustCompile(`^wts_[A-Za-z0-9_-]{43}$`)
	seen := make(map[string]bool, 10000)
	for range 10000 {
		token, hash := NewToken("wts_")
		if !pattern.MatchString(token) || seen[token] || hash != TokenHash(token) {
			t.Fatal("invalid or repeated token")
		}
		seen[token] = true
	}
}

func TestS0_AUTH_1_PHC(t *testing.T) {
	t.Parallel()
	p := newPasswords(clock.NewFake(time.Unix(0, 0)), nil)
	first, err := p.Hash(t.Context(), fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	second, err := p.Hash(t.Context(), fixturePassword)
	if err != nil || first == second || !strings.HasPrefix(first, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatal("bad PHC parameters or salt")
	}
	for _, tc := range []struct {
		password, encoded string
		valid             bool
	}{
		{fixturePassword, first, true},
		{"wrong password", first, false},
		{fixturePassword, "", false},
		{fixturePassword, strings.Replace(first, "v=19", "v=18", 1), false},
		{fixturePassword, strings.Replace(first, "p=1", "p=0", 1), false},
		{fixturePassword, strings.Replace(first, "t=2", "t=2extra", 1), false},
		{fixturePassword, strings.Replace(first, first[strings.LastIndexByte(first, '$')+1:], "bad!", 1), false},
	} {
		valid, upgrade, err := p.Verify(t.Context(), tc.password, tc.encoded)
		if err != nil || valid != tc.valid || upgrade {
			t.Fatalf("verify: valid %t, upgrade %t, error %v", valid, upgrade, err)
		}
	}
}

func TestS0_AUTH_3_HashSlots(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(0, 0))
	entered := make(chan struct{}, 3)
	p := newPasswords(f, func(ctx context.Context, _ string, _ []byte, _ parameters) ([]byte, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	results := make(chan error, 3)
	for range 2 {
		go func() { _, err := p.Hash(ctx, fixturePassword); results <- err }()
	}
	<-entered
	<-entered
	timer := make(chan struct{})
	p.clock = notifyingClock{Clock: f, ready: timer}
	go func() { _, err := p.Hash(t.Context(), fixturePassword); results <- err }()
	<-timer
	f.Advance(5 * time.Second)
	if err := <-results; !errors.Is(err, db.ErrBusy) {
		t.Fatalf("third hash: %v", err)
	}
	cancel()
	for range 2 {
		if err := <-results; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled hash: %v", err)
		}
	}
	cancelled, stop := context.WithCancel(t.Context())
	go func() { _, err := p.Hash(cancelled, fixturePassword); results <- err }()
	<-entered
	stop()
	if err := <-results; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type notifyingClock struct {
	clock.Clock
	ready chan struct{}
}

func (c notifyingClock) NewTimer(d time.Duration) clock.Timer {
	timer := c.Clock.NewTimer(d)
	c.ready <- struct{}{}
	return timer
}

func authFixture(t *testing.T, engine hashEngine) (*Service, *db.DB, *clock.Fake) {
	t.Helper()
	dir := t.TempDir()
	f := clock.NewFake(time.Unix(100, 0))
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: f})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	if _, err := d.Migrate(t.Context(), dir, "test"); err != nil {
		t.Fatal(err)
	}
	factory := New
	if engine != nil {
		factory = func(ctx context.Context, d *db.DB, c clock.Clock, logger *slog.Logger) (*Service, error) {
			return newService(ctx, d, c, logger, newPasswords(c, engine))
		}
	}
	s, err := factory(t.Context(), d, f, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, d, f
}

func addUser(t *testing.T, d *db.DB, hash string) {
	t.Helper()
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		return users.Create(tx.Context(), tx, users.NewUser{ID: "user", Email: "user@test.local", PasswordHash: hash, Name: "User", TZ: "UTC", Lang: "en"})
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS0_AUTH_2_RehashCommitsWithSession(t *testing.T) {
	t.Parallel()
	s, d, _ := authFixture(t, nil)
	old, err := s.passwords.encode(t.Context(), fixturePassword, parameters{memory: 32, passes: 1, threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, d, old)
	signIn := func(hook func(context.Context, *db.Tx, Session) error) error {
		_, _, _, err := s.SignIn(t.Context(), "user@test.local", fixturePassword, netip.Addr{}, "", hook)
		return err
	}
	fixtureErr := errors.New("rollback fixture")
	if err := signIn(func(context.Context, *db.Tx, Session) error { return fixtureErr }); !errors.Is(err, fixtureErr) {
		t.Fatal(err)
	}
	u, err := users.ByID(t.Context(), d.Reader(), "user")
	if err != nil || u.PasswordHash != old {
		t.Fatal("rehash escaped rollback")
	}
	if err := signIn(nil); err != nil {
		t.Fatal(err)
	}
	u, err = users.ByID(t.Context(), d.Reader(), "user")
	if err != nil || u.PasswordHash == old || !strings.Contains(u.PasswordHash, "m=19456,t=2,p=1") {
		t.Fatal("password was not upgraded")
	}
}

func TestS0_AUTH_4_S0_AUTH_5_DummyAndUniformFailure(t *testing.T) {
	t.Parallel()
	var calls int
	s, d, _ := authFixture(t, func(_ context.Context, password string, _ []byte, _ parameters) ([]byte, error) {
		calls++
		hash := TokenHash(password)
		return hash[:], nil
	})
	hash, err := s.HashPassword(t.Context(), fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, d, hash)
	check := func(email, password string) {
		t.Helper()
		before := calls
		_, _, _, err := s.SignIn(t.Context(), email, password, netip.Addr{}, "", nil)
		if !errors.Is(err, ErrInvalidCredentials) || calls-before != 1 {
			t.Fatalf("failure: %v, hash calls: %d", err, calls-before)
		}
	}
	check("unknown@test.local", fixturePassword)
	check("malformed", fixturePassword)
	check("user@test.local", "wrong")
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		return users.SetDisabled(tx.Context(), tx, "user", true)
	}); err != nil {
		t.Fatal(err)
	}
	check("user@test.local", fixturePassword)
}

func TestS0_AUTH_6_S0_AUTH_7_S0_AUTH_8_S0_AUTH_11_S0_AUTH_12_Sessions(t *testing.T) {
	t.Parallel()
	s, d, f := authFixture(t, nil)
	addUser(t, d, "$argon2id$fixture")
	makeSession := func() (Session, string) {
		t.Helper()
		var session Session
		var token string
		if err := d.Write(t.Context(), func(tx *db.Tx) (err error) {
			session, token, err = s.NewSession(tx.Context(), tx, "user", netip.MustParseAddr("192.0.2.10"), "\x00"+strings.Repeat("é", 150))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return session, token
	}
	_, firstToken := makeSession()
	for range 49 {
		f.Advance(time.Millisecond)
		makeSession()
	}
	current, token := makeSession()
	if _, _, err := s.Resolve(t.Context(), firstToken); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("oldest session still active")
	}
	if token == firstToken || current.IP != "192.0.2.10" || len(current.UserAgent) != 256 || current.UserAgent != strings.Repeat("é", 128) {
		t.Fatal("session token or metadata")
	}
	f.Advance(5 * time.Minute)
	for range 2 {
		resolved, _, err := s.Resolve(t.Context(), token)
		if err != nil || resolved.ID != current.ID {
			t.Fatal("valid session was refused")
		}
	}
	s.Start(t.Context())
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	stored, err := SessionByID(t.Context(), d.Reader(), "user", current.ID)
	if err != nil || stored.LastSeenMS != f.Now().UnixMilli() || stored.IdleExpiresMS != f.Now().Add(sessionIdle).UnixMilli() {
		t.Fatal("session was not touched")
	}
	f.Advance(sessionIdle)
	if _, _, err := s.Resolve(t.Context(), token); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("idle session accepted")
	}
	absolute, token := makeSession()
	f.Advance(sessionAbsolute - time.Second)
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), "UPDATE sessions SET idle_expires_ms = expires_ms WHERE id = ?", absolute.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Resolve(t.Context(), token); err != nil {
		t.Fatal(err)
	}
	f.Advance(time.Second)
	if _, _, err := s.Resolve(t.Context(), token); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("absolutely expired session accepted")
	}
	_, token = makeSession()
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		return users.SetDisabled(tx.Context(), tx, "user", true)
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Resolve(t.Context(), token); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("disabled user's session accepted")
	}
}

func TestS0_AUTH_9_Cookies(t *testing.T) {
	t.Parallel()
	for _, secure := range []bool{true, false} {
		w := httptest.NewRecorder()
		WriteCookie(w, secure, "fixture", sessionAbsolute)
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		cookie := w.Result().Cookies()[0]
		req.AddCookie(cookie)
		if cookie.Secure != secure || !cookie.HttpOnly || cookie.Domain != "" || cookie.Path != "/" ||
			cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != int(sessionAbsolute.Seconds()) {
			t.Fatal("incorrect cookie attributes")
		}
		if ReadCookie(req, secure) != "fixture" || ReadCookie(req, !secure) != "" {
			t.Fatal("wrong cookie mode")
		}
		w = httptest.NewRecorder()
		WriteCookie(w, secure, "", 0)
		if !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
			t.Fatal("cookie was not cleared")
		}
	}
}

func TestS0_AUTH_17_S0_AUTH_18_S0_AUTH_19_S0_AUTH_20_ConfirmStore(t *testing.T) {
	t.Parallel()
	s, _, f := authFixture(t, nil)
	binding := Confirmation{SessionID: "s", UserID: "u", Action: "a", Target: "t"}
	for _, bad := range []Confirmation{
		{"other", "u", "a", "t", 0},
		{"s", "other", "a", "t", 0},
		{"s", "u", "other", "t", 0},
		{"s", "u", "a", "other", 0},
		{"s", "u", "a", "t", 1}, // TOTP turned on after the token was given (S18-CNF-1)
	} {
		token, expires := s.IssueConfirm(binding)
		if !strings.HasPrefix(token, "wtc_") || expires != f.Now().Add(5*time.Minute).UnixMilli() {
			t.Fatal("bad confirmation token or expiry")
		}
		if !errors.Is(s.ConsumeConfirm(token, bad), ErrConfirmInvalid) || !errors.Is(s.ConsumeConfirm(token, binding), ErrConfirmInvalid) {
			t.Fatal("mismatch did not burn token")
		}
	}
	token, _ := s.IssueConfirm(binding)
	f.Advance(5 * time.Minute)
	if !errors.Is(s.ConsumeConfirm(token, binding), ErrConfirmInvalid) {
		t.Fatal("expired token accepted")
	}
	token, _ = s.IssueConfirm(binding)
	for range 1000 {
		s.IssueConfirm(binding)
	}
	if !errors.Is(s.ConsumeConfirm(token, binding), ErrConfirmInvalid) {
		t.Fatal("oldest token was retained")
	}
	token, _ = s.IssueConfirm(binding)
	if err := s.ConsumeConfirm(token, binding); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.ConsumeConfirm(token, binding), ErrConfirmInvalid) {
		t.Fatal("used token accepted")
	}
	token, _ = s.IssueConfirm(binding)
	s.DiscardConfirmations(binding.UserID, binding.SessionID)
	if !errors.Is(s.ConsumeConfirm(token, binding), ErrConfirmInvalid) {
		t.Fatal("revoked token accepted")
	}
	if !errors.Is(s.ConsumeConfirm("", binding), ErrConfirmRequired) {
		t.Fatal("empty token classified incorrectly")
	}
}

func settleLogin(t *testing.T, l *limits, email string, ip netip.Addr, o outcome) {
	t.Helper()
	settle, err := l.login(t.Context(), email, ip)
	if err != nil {
		t.Fatal(err)
	}
	settle(o)
}

func TestLoginLimiterPairReset(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(0, 0))
	l := newLimits(f)
	ip := netip.MustParseAddr("192.0.2.9")
	for i := range 4 {
		settleLogin(t, &l, "user@test.local", ip, failed)
		settleLogin(t, &l, fmt.Sprintf("other%d@test.local", i), ip, failed)
	}
	settleLogin(t, &l, "user@test.local", ip, succeeded)
	for range 5 {
		settleLogin(t, &l, "user@test.local", ip, failed)
	}
	if _, err := l.login(t.Context(), "user@test.local", ip); err == nil {
		t.Fatal("pair not throttled")
	}
}

func TestVerifyCurrentThrottlesBySession(t *testing.T) {
	t.Parallel()
	s, _, _ := authFixture(t, nil)
	session := Session{ID: "session", UserID: "user"}
	hash, err := s.HashPassword(t.Context(), fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	if valid, err := s.VerifyCurrent(t.Context(), session, testAddr, fixturePassword, hash, noWrite); !valid || err != nil {
		t.Fatalf("verify right password: %t, %v", valid, err)
	}
	for range 5 {
		if valid, err := s.VerifyCurrent(t.Context(), session, testAddr, "wrong", s.dummy, noWrite); valid || err != nil {
			t.Fatalf("verify: %t, %v", valid, err)
		}
	}
	var limited RateLimited
	if _, err := s.VerifyCurrent(t.Context(), session, testAddr, "wrong", s.dummy, noWrite); !errors.As(err, &limited) || limited.RetryAfter != 3*time.Minute {
		t.Fatalf("limiter: %v", err)
	}
}

func TestS0_AUTH_16_RefusedSignInDoesNotHash(t *testing.T) {
	t.Parallel()
	var calls int
	s, d, _ := authFixture(t, func(_ context.Context, password string, _ []byte, _ parameters) ([]byte, error) {
		calls++
		hash := TokenHash(password)
		return hash[:], nil
	})
	hash, err := s.HashPassword(t.Context(), fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, d, hash)
	addr := netip.MustParseAddr("192.0.2.9")
	attempt := func(email, password string) error {
		_, _, _, err := s.SignIn(t.Context(), email, password, addr, "", nil)
		return err
	}
	for range 4 {
		if err := attempt("user@test.local", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	if err := attempt("user@test.local", fixturePassword); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if err := attempt("user@test.local", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	before := calls
	var limited RateLimited
	if err := attempt("user@test.local", fixturePassword); !errors.As(err, &limited) || calls != before {
		t.Fatal("per-pair refusal hashed a password")
	}
	for i := range 11 {
		if err := attempt(fmt.Sprintf("other%d@test.local", i), "wrong"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	before = calls
	if err := attempt("one-more@test.local", "wrong"); !errors.As(err, &limited) || calls != before {
		t.Fatal("IP refusal hashed a password")
	}
}

// gatedEngine hashes cheaply; while hold is set it parks each call until open is closed.
type gatedEngine struct {
	calls   atomic.Int32
	hold    atomic.Bool
	entered chan struct{}
	open    chan struct{}
}

func (g *gatedEngine) hash(ctx context.Context, password string, _ []byte, _ parameters) ([]byte, error) {
	g.calls.Add(1)
	if g.hold.Load() {
		g.entered <- struct{}{}
		select {
		case <-g.open:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	hash := TokenHash(password)
	return hash[:], nil
}

func TestS0_AUTH_16_ConcurrentAttemptsReserveFailures(t *testing.T) {
	t.Parallel()
	addr := netip.MustParseAddr("192.0.2.9")
	session := Session{ID: "session", UserID: "user"}
	for name, attempt := range map[string]func(context.Context, *Service, string) error{
		"sign-in": func(ctx context.Context, s *Service, _ string) error {
			_, _, _, err := s.SignIn(ctx, "user@test.local", "wrong", addr, "", nil)
			return err
		},
		"confirm": func(ctx context.Context, s *Service, hash string) error {
			valid, err := s.VerifyCurrent(ctx, session, testAddr, "wrong", hash, noWrite)
			if err == nil && !valid {
				return ErrInvalidCredentials
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := &gatedEngine{entered: make(chan struct{}, 2), open: make(chan struct{})}
			s, d, _ := authFixture(t, g.hash)
			hash, err := s.HashPassword(t.Context(), fixturePassword)
			if err != nil {
				t.Fatal(err)
			}
			addUser(t, d, hash)
			for range 3 {
				if err := attempt(t.Context(), s, hash); !errors.Is(err, ErrInvalidCredentials) {
					t.Fatal(err)
				}
			}
			g.hold.Store(true)
			results := make(chan error, 2)
			for range cap(results) {
				go func() { results <- attempt(t.Context(), s, hash) }()
			}
			<-g.entered
			<-g.entered
			calls := g.calls.Load()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			var limited RateLimited
			if err := attempt(ctx, s, hash); !errors.As(err, &limited) || g.calls.Load() != calls {
				t.Fatalf("sixth attempt while two hash: %v", err)
			}
			close(g.open)
			for range cap(results) {
				if err := <-results; !errors.Is(err, ErrInvalidCredentials) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestS0_AUTH_14_EmailDelayCapacity(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(0, 0))
	l := newLimits(f)
	email := "user@test.local"
	for i := range 10 {
		settleLogin(t, &l, email, netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}), failed)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	results := make(chan error, 32)
	for i := range cap(results) {
		go func() {
			settle, err := l.login(ctx, email, netip.AddrFrom4([4]byte{192, 0, 2, byte(100 + i)}))
			if err == nil {
				settle(aborted)
			}
			results <- err
		}()
	}
	deadline := time.Now().Add(3 * time.Second)
	for f.Waiters() != cap(results) {
		if time.Now().After(deadline) {
			t.Fatal("delayed attempts did not fill the limit")
		}
		runtime.Gosched()
	}
	var limited RateLimited
	if _, err := l.login(ctx, email, netip.MustParseAddr("192.0.2.200")); !errors.As(err, &limited) || limited.RetryAfter != 2*time.Second {
		t.Fatal("overflow did not report rate limit")
	}
	f.Advance(2 * time.Second)
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}

func TestS0_AUTH_23_DisconnectAfterHashKeepsFailure(t *testing.T) {
	t.Parallel()
	addr := netip.MustParseAddr("192.0.2.9")
	session := Session{ID: "session", UserID: "user"}
	for name, attempt := range map[string]func(context.Context, *Service, string, string) error{
		"sign-in": func(ctx context.Context, s *Service, password, _ string) error {
			_, _, _, err := s.SignIn(ctx, "user@test.local", password, addr, "", nil)
			return err
		},
		"confirm": func(ctx context.Context, s *Service, password, hash string) error {
			_, err := s.VerifyCurrent(ctx, session, addr, password, hash, noWrite)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var disconnect atomic.Pointer[context.CancelFunc]
			s, d, _ := authFixture(t, func(_ context.Context, password string, _ []byte, _ parameters) ([]byte, error) {
				// The client goes away while the hash runs; the hash still completes.
				if cancel := disconnect.Load(); cancel != nil {
					(*cancel)()
				}
				hash := TokenHash(password)
				return hash[:], nil
			})
			hash, err := s.HashPassword(t.Context(), fixturePassword)
			if err != nil {
				t.Fatal(err)
			}
			addUser(t, d, hash)
			for i := range 5 {
				ctx, cancel := context.WithCancel(t.Context())
				disconnect.Store(&cancel)
				password := "wrong"
				if i%2 == 1 {
					password = fixturePassword
				}
				if err := attempt(ctx, s, password, hash); err == nil {
					t.Fatalf("attempt %d succeeded after the client left", i)
				}
				cancel()
			}
			disconnect.Store(nil)
			var limited RateLimited
			if err := attempt(t.Context(), s, fixturePassword, hash); !errors.As(err, &limited) {
				t.Fatalf("five abandoned attempts were not counted: %v", err)
			}
		})
	}
}
