package sites

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// namesGrace is how long the name servers may be silent before the health says so, and how long they must answer before
// it is good again.
const namesGrace = 2 * time.Minute

// nameServers follows the hub's name servers from the first check they left without an answer. Results do not count
// then (S2-RUN-8), so nothing else would say that the checks by name stopped (S2-RUN-10).
type nameServers struct {
	clock clock.Clock

	mu            sync.Mutex
	silentSince   time.Time // zero while nothing is wrong
	answeredSince time.Time // of a silence that the health reports and that seems to be over
}

func (n *nameServers) silent() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.silentSince.IsZero() {
		n.silentSince = n.clock.Now()
	}
	n.answeredSince = time.Time{}
}

// answered ends a short silence at once. One that the health reports ends after namesGrace of answers, so the message
// about it goes out before the recovery and servers that come and go open one incident.
func (n *nameServers) answered() {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.clock.Now()
	reported := now.Sub(n.silentSince) > namesGrace
	if reported && n.answeredSince.IsZero() {
		n.answeredSince = now
	}
	if !reported || now.Sub(n.answeredSince) >= namesGrace {
		n.silentSince, n.answeredSince = time.Time{}, time.Time{}
	}
}

func (n *nameServers) forget() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.silentSince, n.answeredSince = time.Time{}, time.Time{}
}

// state reports whether the servers are silent now and since when something has been wrong.
func (n *nameServers) state() (silent bool, since time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.silentSince.IsZero() && n.answeredSince.IsZero(), n.silentSince
}

func (n *nameServers) check(context.Context) error {
	if _, since := n.state(); !since.IsZero() && n.clock.Now().Sub(since) > namesGrace {
		return errors.New("the name servers of the hub do not answer, so checks by name do not count")
	}
	return nil
}

// NamesSilent reports whether the hub's name servers left the latest question without an answer.
func (s *Service) NamesSilent() bool {
	silent, _ := s.names.state()
	return silent
}

// askNameServers asks again only after a check got no answer: a hub without problems sends nothing.
func (s *Service) askNameServers(ctx context.Context) error {
	if _, since := s.names.state(); since.IsZero() {
		return nil
	}
	if !s.online() {
		s.names.forget() // The component "network" says it.
		return nil
	}
	answer := s.dns.ServersAnswer(ctx)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case answer:
		s.names.answered()
	default:
		s.names.silent()
	}
	return nil
}
