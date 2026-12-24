package auth

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
)

// RateLimited is a refusal with the duration until a retry.
type RateLimited struct{ RetryAfter time.Duration }

func (RateLimited) Error() string { return "rate limited" }

// outcome settles an attempt whose failure and hash were reserved before hashing.
type outcome int

const (
	// aborted: an error before the hash ran; everything reserved returns.
	aborted outcome = iota
	// failed: the hash ran and the attempt did not complete; the failure and the hash stay spent.
	failed
	// succeeded: the attempt completed; the failure returns, the hash stays spent.
	succeeded
	// abandoned: the client left during the login_email delay; the failure stays spent, the hash returns.
	abandoned
	// passed: the password was right and the code step follows; the failure returns without clearing earlier
	// failures, the hash stays spent (S18-LOG-4).
	passed
)

type limits struct {
	clock                       clock.Clock
	pair, ip, net, email        *ratelimit.Limiter
	confirmSession, confirmUser *ratelimit.Limiter
	hashIP, hashUser            *ratelimit.Limiter
	codeUser                    *ratelimit.Limiter
	delayed                     chan struct{}
	entered                     *signInRequests
}

const (
	signInsPerAddress = 20
	signInsPerNet     = 100
	signInsTotal      = 1000
)

// signInRequests counts the sign-in requests in work. Each holds memory for its body before any limiter is asked.
type signInRequests struct {
	mu    sync.Mutex
	total int
	keys  map[string]int
}

// enter counts one more request of an address; it refuses one over the address's, its network's or the hub's share.
func (s *signInRequests) enter(ip netip.Addr) (func(), bool) {
	shares := map[string]int{ratelimit.IPKey(ip): signInsPerAddress}
	if key, ok := ratelimit.NetKey(ip); ok {
		shares[key] = signInsPerNet
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.total >= signInsTotal {
		return nil, false
	}
	for key, share := range shares {
		if s.keys[key] >= share {
			return nil, false
		}
	}
	s.total++
	for key := range shares {
		s.keys[key]++
	}
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.total--
		for key := range shares {
			if s.keys[key]--; s.keys[key] == 0 {
				delete(s.keys, key)
			}
		}
	}), true
}

func newLimits(c clock.Clock) limits {
	newLimit := func(name string, n int) *ratelimit.Limiter {
		return ratelimit.New(c, ratelimit.Rule{Name: name, Events: n, Per: 15 * time.Minute}, 4096)
	}
	return limits{
		clock: c, pair: newLimit("login_email_ip", 5), ip: newLimit("login_ip", 20), net: newLimit("login_net", 100),
		email: newLimit("login_email", 10), delayed: make(chan struct{}, 32),
		confirmSession: newLimit("confirm_session", 5), confirmUser: newLimit("confirm_user", 10),
		hashIP: newLimit("hash_ip", 60), hashUser: newLimit("hash_user", 60),
		codeUser: ratelimit.New(c, ratelimit.Rule{Name: "code_user", Events: 20, Per: time.Hour}, 4096),
		entered:  &signInRequests{keys: map[string]int{}},
	}
}

// EnterSignIn admits a sign-in request before its body is read, so that unfinished requests cannot fill the memory
// (S0-AUTH-28). It refuses an address without failures left and one with too many requests in work, and charges
// nothing. The caller runs the returned function when the request is done.
func (s *Service) EnterSignIn(ip netip.Addr) (func(), error) {
	gates := []gate{{s.limits.ip, ratelimit.IPKey(ip)}}
	if key, ok := ratelimit.NetKey(ip); ok {
		gates = append(gates, gate{s.limits.net, key})
	}
	for _, g := range gates {
		if ok, wait := g.limiter.Check(g.key); !ok {
			return nil, RateLimited{wait}
		}
	}
	leave, ok := s.limits.entered.enter(ip)
	if !ok {
		return nil, RateLimited{time.Second}
	}
	return leave, nil
}

func (l *limits) all() []*ratelimit.Limiter {
	return []*ratelimit.Limiter{l.pair, l.ip, l.net, l.email, l.confirmSession, l.confirmUser, l.hashIP, l.hashUser, l.codeUser}
}

func emailKey(email string) string {
	hash := TokenHash(email)
	return string(hash[:])
}

func pairKey(email string, ip netip.Addr) string { return emailKey(email) + ratelimit.IPKey(ip) }

// gate is one limiter key an attempt reserves before hashing.
type gate struct {
	limiter *ratelimit.Limiter
	key     string
}

// reserve takes one token from every gate before hashing, so concurrent attempts cannot pass a limit together;
// it takes none when any gate refuses and reports the longest wait among the refusing gates. A refused attempt
// creates no bucket, so a flood of them cannot evict the failures of other keys (S0-AUTH-27).
func reserve(gates []gate) error {
	var wait time.Duration
	for _, g := range gates {
		if ok, retry := g.limiter.Check(g.key); !ok {
			wait = max(wait, retry)
		}
	}
	if wait > 0 {
		return RateLimited{wait}
	}
	for i, g := range gates {
		if ok, wait := g.limiter.Allow(g.key); !ok {
			refund(gates[:i])
			return RateLimited{wait}
		}
	}
	return nil
}

func refund(gates []gate) {
	for _, g := range gates {
		g.limiter.Refund(g.key)
	}
}

// login reserves a failed attempt and a hash; the returned function settles them and must be called once.
func (l *limits) login(ctx context.Context, email string, ip netip.Addr) (func(outcome), error) {
	return l.signIn(ctx, email, ip, []gate{{l.hashIP, ratelimit.IPKey(ip)}})
}

// code reserves a failed attempt of the sign-in code step, which hashes nothing (S18-LOG-4). An authenticator code
// also reserves a wrong code of the account, whatever the address; a recovery code is too long to guess and passes
// while that budget is spent (S18-LOG-5).
func (l *limits) code(ctx context.Context, email, user string, ip netip.Addr, authenticator bool) (func(outcome), error) {
	if !authenticator {
		return l.signIn(ctx, email, ip, nil)
	}
	wrong := []gate{{l.codeUser, user}}
	if err := reserve(wrong); err != nil {
		return nil, err
	}
	settle, err := l.signIn(ctx, email, ip, nil)
	if err != nil {
		refund(wrong)
		return nil, err
	}
	return func(o outcome) {
		settle(o)
		if o != failed {
			refund(wrong)
		}
	}, nil
}

func (l *limits) signIn(ctx context.Context, email string, ip netip.Addr, hashes []gate) (func(outcome), error) {
	pair := gate{l.pair, pairKey(email, ip)}
	failures := []gate{pair, {l.ip, ratelimit.IPKey(ip)}}
	if key, ok := ratelimit.NetKey(ip); ok {
		failures = append(failures, gate{l.net, key})
	}
	if err := reserve(slices.Concat(failures, hashes)); err != nil {
		return nil, err
	}
	settle := func(o outcome) {
		switch o {
		case failed:
			l.email.Charge(emailKey(email))
		case succeeded:
			l.pair.Reset(pair.key)
			refund(failures[1:])
		case passed:
			refund(failures)
		case abandoned:
			refund(hashes)
		default:
			refund(slices.Concat(failures, hashes))
		}
	}
	if ok, _ := l.email.Check(emailKey(email)); ok {
		return settle, nil
	}
	select {
	case l.delayed <- struct{}{}:
		if err := l.clock.Sleep(ctx, 2*time.Second); err != nil {
			<-l.delayed
			// A dropped attempt still costs its addresses, so holding the delay slots is not free (S0-AUTH-24).
			settle(abandoned)
			return nil, err
		}
		return func(o outcome) { <-l.delayed; settle(o) }, nil
	default:
		settle(aborted)
		return nil, RateLimited{2 * time.Second}
	}
}

// confirm reserves a failed confirmation and a hash; the returned function settles them and must be called once.
func (l *limits) confirm(s Session, ip netip.Addr) (func(outcome), error) {
	failures := []gate{{l.confirmSession, s.ID}, {l.confirmUser, s.UserID}}
	hashes := []gate{{l.hashIP, ratelimit.IPKey(ip)}, {l.hashUser, s.UserID}}
	if err := reserve(slices.Concat(failures, hashes)); err != nil {
		return nil, err
	}
	return func(o outcome) {
		switch o {
		case succeeded:
			refund(failures)
		case aborted:
			refund(slices.Concat(failures, hashes))
		}
	}, nil
}
