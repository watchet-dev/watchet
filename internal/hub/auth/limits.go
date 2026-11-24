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

func (l *limits) login(ctx context.Context, email string, ip netip.Addr) (func(), error) {
	pairOK, pairWait := l.pair.Check(pairKey(email, ip))
	ipOK, ipWait := l.ip.Check(ratelimit.IPKey(ip))
	if !pairOK || !ipOK {
		return nil, RateLimited{max(pairWait, ipWait)}
	}
	if ok, _ := l.email.Check(emailKey(email)); ok {
		return func() {}, nil
	}
	select {
	case l.delayed <- struct{}{}:
		release := func() { <-l.delayed }
		if err := l.clock.Sleep(ctx, 2*time.Second); err != nil {
			release()
			return nil, err
		}
		return release, nil
	default:
		return nil, RateLimited{2 * time.Second}
	}
}

func (l *limits) loginFailure(email string, ip netip.Addr) {
	l.pair.Charge(pairKey(email, ip))
	l.ip.Charge(ratelimit.IPKey(ip))
	l.email.Charge(emailKey(email))
}

func (l *limits) loginSuccess(email string, ip netip.Addr) { l.pair.Reset(pairKey(email, ip)) }

func (l *limits) checkConfirm(s Session) error {
	sessionOK, sessionWait := l.confirmSession.Check(s.ID)
	userOK, userWait := l.confirmUser.Check(s.UserID)
	if !sessionOK || !userOK {
		return RateLimited{max(sessionWait, userWait)}
	}
	return nil
}

func (l *limits) confirmFailure(s Session) {
	l.confirmSession.Charge(s.ID)
	l.confirmUser.Charge(s.UserID)
}
