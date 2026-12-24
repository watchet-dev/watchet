package auth

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

var testAddr = netip.MustParseAddr("192.0.2.9")

func noWrite() error { return nil }

func waitSleepers(t *testing.T, f *clock.Fake, n int) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for f.Waiters() != n {
		if time.Now().After(deadline) {
			t.Fatalf("%d attempts waiting in the delay, want %d", f.Waiters(), n)
		}
		runtime.Gosched()
	}
}

func TestS0_AUTH_28_SignInRequestsInWork(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(0, 0))
	s := &Service{limits: newLimits(f)}
	enter := func(ip netip.Addr, want bool) func() {
		t.Helper()
		leave, err := s.EnterSignIn(ip)
		if limited := errors.As(err, new(RateLimited)); limited == want || err != nil && !limited {
			t.Fatalf("%s: %v, want admitted %v", ip, err, want)
		}
		return leave
	}
	var leaves []func()
	for range signInsPerAddress {
		leaves = append(leaves, enter(testAddr, true))
	}
	enter(testAddr, false)
	other := netip.MustParseAddr("198.51.100.7")
	enter(other, true)()
	leaves[0]()
	leaves[0]()
	leaves = append(leaves[1:], enter(testAddr, true))
	enter(testAddr, false)
	for _, leave := range leaves {
		leave()
	}
	// The /64s of one IPv6 customer share a budget.
	v6 := func(i int) netip.Addr { return netip.MustParseAddr(fmt.Sprintf("2001:db8:1:%x::1", i)) }
	leaves = nil
	for i := range signInsPerNet {
		leaves = append(leaves, enter(v6(i), true))
	}
	enter(v6(signInsPerNet), false)
	for _, leave := range leaves {
		leave()
	}
	if s.limits.entered.total != 0 || len(s.limits.entered.keys) != 0 {
		t.Fatalf("%d requests and %d keys left", s.limits.entered.total, len(s.limits.entered.keys))
	}
	// An address without failures left is refused before its body is read; the check itself costs nothing.
	for i := range 20 {
		enter(testAddr, true)()
		settleLogin(t, &s.limits, fmt.Sprintf("user%d@test.local", i), testAddr, failed)
	}
	enter(testAddr, false)
	enter(other, true)()
}

func TestS0_AUTH_24_AbandonedDelayKeepsFailure(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(0, 0))
	l := newLimits(f)
	owner := "owner@test.local"
	for i := range 10 {
		settleLogin(t, &l, owner, netip.AddrFrom4([4]byte{192, 0, 2, byte(1 + i%2)}), failed)
	}
	// Five attempts per address fit login_email_ip: six addresses park 30 attempts in the delay, then drop them.
	attacker := func(i int) netip.Addr { return netip.AddrFrom4([4]byte{198, 51, 100, byte(1 + i/5)}) }
	const parked = 30
	ctx, cancel := context.WithCancel(t.Context())
	results := make(chan error, parked)
	for i := range parked {
		go func() {
			_, err := l.login(ctx, owner, attacker(i))
			results <- err
		}()
	}
	waitSleepers(t, f, parked)
	cancel()
	for range parked {
		if err := <-results; !errors.Is(err, context.Canceled) {
			t.Fatalf("abandoned attempt: %v", err)
		}
	}
	// A gone client: an attempt that is not refused at once returns from the delay with an error.
	gone, stop := context.WithCancel(t.Context())
	stop()
	for a := range parked / 5 {
		var limited RateLimited
		if _, err := l.login(gone, owner, attacker(a*5)); !errors.As(err, &limited) {
			t.Fatalf("%v: five abandoned attempts were free: %v", attacker(a*5), err)
		}
	}
	// Nothing was hashed for the abandoned attempts, so the address keeps its whole hash_ip budget.
	for i := range 60 {
		settleLogin(t, &l, fmt.Sprintf("other%d@test.local", i), attacker(0), succeeded)
	}
	done := make(chan error, 1)
	go func() {
		settle, err := l.login(t.Context(), owner, netip.MustParseAddr("203.0.113.7"))
		if err == nil {
			settle(succeeded)
		}
		done <- err
	}()
	waitSleepers(t, f, 1)
	f.Advance(2 * time.Second)
	if err := <-done; err != nil {
		t.Fatalf("owner sign-in: %v", err)
	}
}

func TestS0_AUTH_14_S0_AUTH_16_S0_AUTH_25_HashBudgets(t *testing.T) {
	t.Parallel()
	const budget = 60
	same := testAddr
	spread := func(i int) netip.Addr { return netip.AddrFrom4([4]byte{198, 51, 100, byte(1 + i)}) }
	one := func(int) Session { return Session{ID: "session", UserID: "user"} }
	many := func(i int) Session { return Session{ID: fmt.Sprintf("session%d", i), UserID: fmt.Sprintf("user%d", i)} }
	confirm := func(addr func(int) netip.Addr, session func(int) Session) func(context.Context, *Service, string, int) error {
		return func(ctx context.Context, s *Service, hash string, i int) error {
			valid, err := s.VerifyCurrent(ctx, session(i), addr(i), fixturePassword, hash, noWrite)
			if err == nil && !valid {
				return ErrInvalidCredentials
			}
			return err
		}
	}
	for name, attempt := range map[string]func(context.Context, *Service, string, int) error{
		"sign-in hash_ip": func(ctx context.Context, s *Service, _ string, _ int) error {
			_, _, _, err := s.SignIn(ctx, "user@test.local", fixturePassword, same, "", nil)
			return err
		},
		"confirm hash_ip":   confirm(func(int) netip.Addr { return same }, many),
		"confirm hash_user": confirm(spread, one),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			s, d, _ := authFixture(t, func(_ context.Context, password string, _ []byte, _ parameters) ([]byte, error) {
				calls.Add(1)
				hash := TokenHash(password)
				return hash[:], nil
			})
			hash, err := s.HashPassword(t.Context(), fixturePassword)
			if err != nil {
				t.Fatal(err)
			}
			addUser(t, d, hash)
			start := calls.Load()
			for i := range budget {
				if err := attempt(t.Context(), s, hash, i); err != nil {
					t.Fatalf("attempt %d: %v", i, err)
				}
			}
			var limited RateLimited
			if err := attempt(t.Context(), s, hash, budget); !errors.As(err, &limited) || limited.RetryAfter != 15*time.Second {
				t.Fatalf("attempt %d with the right password: %v", budget+1, err)
			}
			if hashed := calls.Load() - start; hashed != budget {
				t.Fatalf("%d hashes, want %d: the refused attempt hashed", hashed, budget)
			}
		})
	}
}

func TestS0_AUTH_14_S0_AUTH_26_IPv6NetBudget(t *testing.T) {
	t.Parallel()
	l := newLimits(clock.NewFake(time.Unix(0, 0)))
	subnet := func(i int) netip.Addr {
		return netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0x00, 0x07, 0x00, byte(i), 15: 1})
	}
	for i := range 100 {
		settleLogin(t, &l, fmt.Sprintf("guess%d@test.local", i), subnet(i), failed)
	}
	var limited RateLimited
	other := netip.MustParseAddr("2001:db8:7:ff00::5")
	if _, err := l.login(t.Context(), "fresh@test.local", other); !errors.As(err, &limited) || limited.RetryAfter != 9*time.Second {
		t.Fatalf("101st failure in one /48: %v", err)
	}
	for i := range 120 {
		settleLogin(t, &l, fmt.Sprintf("v4-%d@test.local", i), netip.AddrFrom4([4]byte{198, 51, byte(i), 1}), failed)
	}
}

func TestS0_AUTH_23_FailedWriteKeepsFailure(t *testing.T) {
	t.Parallel()
	s, d, _ := authFixture(t, nil)
	hash, err := s.HashPassword(t.Context(), fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, d, hash)
	session := Session{ID: "session", UserID: "user"}
	broken := errors.New("write failed")
	for i := range 5 {
		if _, err := s.VerifyCurrent(t.Context(), session, testAddr, fixturePassword, hash, func() error { return broken }); !errors.Is(err, broken) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	var limited RateLimited
	if _, err := s.VerifyCurrent(t.Context(), session, testAddr, fixturePassword, hash, noWrite); !errors.As(err, &limited) {
		t.Fatalf("five confirmations whose write failed were not counted: %v", err)
	}
}

// A refused attempt leaves no bucket behind: otherwise a network over its budget could send refused attempts from new
// addresses, for free, until every other address' failures are evicted.
func TestS0_AUTH_27_RefusedAttemptsEvictNoFailures(t *testing.T) {
	t.Parallel()
	l := newLimits(clock.NewFake(time.Unix(0, 0)))
	for i := range 20 {
		settleLogin(t, &l, fmt.Sprintf("guess%d@test.local", i/5), testAddr, failed)
	}
	flood := func(i int) netip.Addr {
		return netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0x00, 0x07, byte(i >> 8), byte(i), 15: 1})
	}
	for i := range 100 {
		settleLogin(t, &l, fmt.Sprintf("spent%d@test.local", i), flood(i), failed)
	}
	var limited RateLimited
	for i := range 5000 {
		if _, err := l.login(t.Context(), fmt.Sprintf("flood%d@test.local", i), flood(100+i)); !errors.As(err, &limited) {
			t.Fatalf("flood attempt %d: %v", i, err)
		}
	}
	if _, err := l.login(t.Context(), "guess0@test.local", testAddr); !errors.As(err, &limited) {
		t.Fatalf("the flood cleared the failures of another address: %v", err)
	}
}
