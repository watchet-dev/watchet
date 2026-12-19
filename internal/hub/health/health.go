// Package health publishes the hub's cached health status.
package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sync"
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
	name   string
	check  Check
	result status
}

// Registry owns cached health and its pre-start component registrations.
type Registry struct {
	clock      clock.Clock
	db         *db.DB
	version    string
	mu         sync.RWMutex
	frozen     bool
	database   status
	components []*registered
}

// New makes a registry with optimistic health before the first probe.
func New(c clock.Clock, d *db.DB, version string) *Registry {
	return &Registry{clock: c, db: d, version: version, database: status{Component: Component{OK: true}}}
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
	out := Snapshot{OK: r.database.OK, DBOK: r.database.OK, Version: r.version, Components: make(map[string]Component, len(r.components))}
	for _, c := range r.components {
		out.Components[c.name] = c.result.Component
		out.OK = out.OK && c.result.OK
	}
	return out
}

// Probe runs one evaluation of the database and every component.
func (r *Registry) Probe(ctx context.Context) error {
	r.mu.RLock()
	components := append([]*registered(nil), r.components...)
	r.mu.RUnlock()
	var checks sync.WaitGroup
	componentErrors := make([]error, len(components))
	for i, c := range components {
		checks.Go(func() {
			checkCtx, cancel := clock.WithTimeout(ctx, r.clock, 2*time.Second)
			defer cancel()
			componentErrors[i] = c.check(checkCtx)
			if componentErrors[i] == nil && checkCtx.Err() != nil {
				componentErrors[i] = checkCtx.Err()
			}
		})
	}
	dbCtx, cancel := clock.WithTimeout(ctx, r.clock, 5*time.Second)
	databaseErr := r.db.Write(dbCtx, func(*db.Tx) error { return nil })
	cancel()
	checks.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.database.record(databaseErr)
	for i, c := range components {
		c.result.record(componentErrors[i])
	}
	return nil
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
