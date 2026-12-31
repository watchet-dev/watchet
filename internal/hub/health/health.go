// Package health publishes the hub's cached health status.
package health

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/redact"
)

// Check evaluates a component. Its error may be included in the public status.
type Check func(context.Context) error

// Component is the public state of a registered subsystem.
type Component struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Snapshot is the current cached health state.
type Snapshot struct {
	OK         bool                 `json:"ok"`
	Version    string               `json:"version"`
	DBOK       bool                 `json:"db_ok"`
	Components map[string]Component `json:"components"`
}

type status struct {
	Component
	strikes int
}

func (s *status) record(err error) {
	if err == nil {
		*s = status{Component: Component{OK: true}}
		return
	}
	s.strikes = min(s.strikes+1, 3)
	if s.strikes == 3 {
		detail := redact.String(err.Error())
		detail = detail[:min(len(detail), 200)]
		for !utf8.ValidString(detail) {
			detail = detail[:len(detail)-1]
		}
		s.Component = Component{Detail: detail}
	}
}

type registered struct {
	name    string
	check   Check
	result  status
	running atomic.Bool
}

// Registry owns cached health and its pre-start component registrations.
type Registry struct {
	clock      clock.Clock
	db         *db.DB
	version    string
	mu         sync.RWMutex
	frozen     bool
	database   registered
	components []*registered
}

// New makes a registry with optimistic health before the first probe.
func New(c clock.Clock, d *db.DB, version string) *Registry {
	r := &Registry{clock: c, db: d, version: version}
	r.database.check = func(ctx context.Context) error { return d.Write(ctx, func(*db.Tx) error { return nil }) }
	r.database.result.OK = true
	return r
}

var validName = regexp.MustCompile(`^[a-z_]{2,32}$`)

// Register adds one unique component during registration.
func (r *Registry) Register(name string, c Check) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return errors.New("health registry is frozen")
	}
	if !validName.MatchString(name) || c == nil {
		return errors.New("invalid health component")
	}
	for _, component := range r.components {
		if component.name == name {
			return errors.New("duplicate health component")
		}
	}
	r.components = append(r.components, &registered{name: name, check: c, result: status{Component: Component{OK: true}}})
	return nil
}

// Freeze completes component registration.
func (r *Registry) Freeze() { r.mu.Lock(); defer r.mu.Unlock(); r.frozen = true }

// Snapshot returns a copy of cached health.
func (r *Registry) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := Snapshot{OK: r.database.result.OK, DBOK: r.database.result.OK, Version: r.version, Components: make(map[string]Component, len(r.components))}
	for _, c := range r.components {
		out.Components[c.name] = c.result.Component
		out.OK = out.OK && c.result.OK
	}
	return out
}

// Probe runs one evaluation of the database and every component. It always ends: a check that does not return in time
// counts as failed.
func (r *Registry) Probe(ctx context.Context) error {
	r.mu.RLock()
	components := append([]*registered(nil), r.components...)
	r.mu.RUnlock()
	var checks sync.WaitGroup
	componentErrors := make([]error, len(components))
	for i, c := range components {
		checks.Go(func() {
			componentErrors[i] = r.ask(ctx, c, 2*time.Second)
		})
	}
	databaseErr := r.ask(ctx, &r.database, 5*time.Second)
	checks.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.database.result.record(databaseErr)
	for i, c := range components {
		c.result.record(componentErrors[i])
	}
	return nil
}

// answerGrace is how long a check may take to return after its context ended, in real time.
const answerGrace = time.Second

var errNoAnswer = errors.New("the check does not answer")

// ask runs a check and waits for it no longer than the limit: a call on a stalled disk ignores its context. Such a
// check is not started again until it returns.
func (r *Registry) ask(ctx context.Context, c *registered, limit time.Duration) error {
	if !c.running.CompareAndSwap(false, true) {
		return errNoAnswer
	}
	ctx, cancel := clock.WithTimeout(ctx, r.clock, limit)
	defer cancel()
	answer := make(chan error, 1)
	go func() {
		err := c.check(ctx)
		c.running.Store(false)
		answer <- err
	}()
	var err error
	select {
	case err = <-answer:
	case <-ctx.Done():
		// A check that heeds its context returns now, with an error of its own.
		grace := clock.Real().NewTimer(answerGrace)
		defer grace.Stop()
		select {
		case err = <-answer:
		case <-grace.C():
			return errNoAnswer
		}
	}
	return cmp.Or(err, ctx.Err())
}

// Handler writes the cached health snapshot without making a database call. Callers that detail approves get
// the whole snapshot; everyone else gets only the status, so the version and failure details stay private.
func (r *Registry) Handler(detail func(*http.Request) bool) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, req *http.Request) error {
		snapshot := r.Snapshot()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if !snapshot.OK {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		if detail(req) {
			return json.NewEncoder(w).Encode(snapshot)
		}
		return json.NewEncoder(w).Encode(struct {
			OK bool `json:"ok"`
		}{snapshot.OK})
	}
}
