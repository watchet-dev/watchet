package auth

import (
	"context"
	"net/netip"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
)

// RateLimited is a refusal with the duration until a retry.
type RateLimited struct{ RetryAfter time.Duration }

func (RateLimited) Error() string { return "rate limited" }

// outcome settles an attempt whose failure was reserved before hashing.
type outcome int

const (
	aborted outcome = iota
	failed
	succeeded
)

type limits struct {
	clock                                        clock.Clock
	pair, ip, email, confirmSession, confirmUser *ratelimit.Limiter
	delayed                                      chan struct{}
}

func newLimits(c clock.Clock) limits {
	newLimit := func(name string, n int) *ratelimit.Limiter {
		return ratelimit.New(c, ratelimit.Rule{Name: name, Events: n, Per: 15 * time.Minute}, 4096)
	}
	return limits{
		clock: c, pair: newLimit("login_email_ip", 5), ip: newLimit("login_ip", 20),
		email: newLimit("login_email", 10), delayed: make(chan struct{}, 32),
		confirmSession: newLimit("confirm_session", 5), confirmUser: newLimit("confirm_user", 10),
	}
}

func emailKey(email string) string {
	hash := TokenHash(email)
	return string(hash[:])
}

func pairKey(email string, ip netip.Addr) string { return emailKey(email) + ratelimit.IPKey(ip) }

// reserve takes one failure from both limiters before hashing, so concurrent attempts cannot pass
// a limit together; it takes none when either refuses.
func reserve(first *ratelimit.Limiter, firstKey string, second *ratelimit.Limiter, secondKey string) error {
	ok, wait := first.Allow(firstKey)
	if !ok {
		_, secondWait := second.Check(secondKey)
		return RateLimited{max(wait, secondWait)}
	}
	if ok, wait := second.Allow(secondKey); !ok {
		first.Refund(firstKey)
		return RateLimited{wait}
	}
	return nil
}

// login reserves a failed attempt; the returned function settles it and must be called once.
func (l *limits) login(ctx context.Context, email string, ip netip.Addr) (func(outcome), error) {
	pair, addr := pairKey(email, ip), ratelimit.IPKey(ip)
	if err := reserve(l.pair, pair, l.ip, addr); err != nil {
		return nil, err
	}
	settle := func(o outcome) {
		switch o {
		case failed:
			l.email.Charge(emailKey(email))
		case succeeded:
			l.pair.Reset(pair)
			l.ip.Refund(addr)
		default:
			l.pair.Refund(pair)
			l.ip.Refund(addr)
		}
	}
	if ok, _ := l.email.Check(emailKey(email)); ok {
		return settle, nil
	}
	select {
	case l.delayed <- struct{}{}:
		if err := l.clock.Sleep(ctx, 2*time.Second); err != nil {
			<-l.delayed
			settle(aborted)
			return nil, err
		}
		return func(o outcome) { <-l.delayed; settle(o) }, nil
	default:
		settle(aborted)
		return nil, RateLimited{2 * time.Second}
	}
}

// confirm reserves a failed confirmation; the returned function settles it and must be called once.
func (l *limits) confirm(s Session) (func(failure bool), error) {
	if err := reserve(l.confirmSession, s.ID, l.confirmUser, s.UserID); err != nil {
		return nil, err
	}
	return func(failure bool) {
		if !failure {
			l.confirmSession.Refund(s.ID)
			l.confirmUser.Refund(s.UserID)
		}
	}, nil
}
