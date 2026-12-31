package gateway

import (
	"context"
	"time"
)

// Agents that share a token (a cloned machine) replace each other at every reconnect, at most a minute apart. One
// replacement is normal: a server moved to new hardware while the old one still ran.
const (
	sharedReplacements = 3
	sharedWindow       = 10 * time.Minute
	sharedLogEvery     = time.Hour
)

type replacements struct {
	last   [sharedReplacements]time.Time // the newest first
	logged time.Time
}

func (r *replacements) shared(now time.Time) bool {
	oldest := r.last[sharedReplacements-1]
	return !oldest.IsZero() && now.Sub(oldest) <= sharedWindow
}

// noteReplaced counts a replaced session whose agent was still there to answer the close (S1-GW-15). A server that only
// lost its network does not answer on the old connection.
func (g *Gateway) noteReplaced(ctx context.Context, serverID string) {
	now := g.clock.Now()
	g.mu.Lock()
	r := g.replaced[serverID]
	if r == nil {
		r = &replacements{}
		g.replaced[serverID] = r
	}
	copy(r.last[1:], r.last[:])
	r.last[0] = now
	warn := r.shared(now) && (r.logged.IsZero() || now.Sub(r.logged) >= sharedLogEvery)
	if warn {
		r.logged = now
	}
	g.mu.Unlock()
	if warn {
		g.log.WarnContext(ctx, "two agents share one server token and replace each other", "server_id", serverID)
	}
}

// TokenShared reports whether two running agents use the server's token right now.
func (g *Gateway) TokenShared(serverID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.replaced[serverID]
	return r != nil && r.shared(g.clock.Now())
}
