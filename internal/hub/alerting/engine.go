package alerting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

var (
	// ErrInvalidEvent marks events that do not match the registered kind or workspace.
	ErrInvalidEvent = errors.New("invalid alert event")
	validName       = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)
)

// Engine owns the source and kind catalogs and records incidents.
type Engine struct {
	db        *db.DB
	clock     clock.Clock
	log       *slog.Logger
	publicURL func() string
	sources   map[string]SourceResolver
	kinds     map[string]KindSpec
	order     []KindSpec
	frozen    bool
	wake      func()
	direct    NotifierLookup
	fallback  fallbackState

	healthWait     time.Duration
	healthWriting  atomic.Bool
	lateJobs       func(from time.Time) (late []jobs.Late, undecided []string)
	databaseFailed time.Time // used by the hub health job alone
}

// New registers the platform's sources and kinds.
func New(d *db.DB, c clock.Clock, log *slog.Logger, publicURL func() string) *Engine {
	if log == nil {
		log = slog.Default()
	}
	e := &Engine{
		db: d, clock: c, log: log, publicURL: publicURL,
		sources: map[string]SourceResolver{"hub": nil, "workspace": nil, "channel": nil},
		kinds:   make(map[string]KindSpec), healthWait: healthWriteWait,
	}
	e.addKind(KindSpec{Name: hubHealth, SourceType: "hub", Severity: Critical, DefaultOn: true, HubLevel: true})
	e.addKind(KindSpec{Name: "workspace_admin_joined", SourceType: "workspace", Severity: Info, Point: true, DefaultOn: true, Mandatory: true})
	e.addKind(KindSpec{Name: "workspace_owner_changed", SourceType: "workspace", Severity: Info, Point: true, DefaultOn: true, Mandatory: true})
	e.addKind(KindSpec{Name: floodKind, SourceType: "workspace", Severity: Warning, Point: true, DefaultOn: true})
	e.addKind(KindSpec{Name: "channel_failing", SourceType: "channel", Severity: Critical, DefaultOn: true, Relay: true})
	e.addKind(KindSpec{Name: "hub_channel_failing", SourceType: "hub", Severity: Critical, DefaultOn: true, HubLevel: true, Relay: true})
	return e
}

// RegisterSource adds a source before startup. A nil resolver supplies no routing overrides or mute.
func (e *Engine) RegisterSource(name string, resolver SourceResolver) error {
	if _, exists := e.sources[name]; e.frozen || exists || !validName.MatchString(name) {
		return errors.New("invalid alert source registration")
	}
	e.sources[name] = resolver
	return nil
}

// RegisterKind adds a kind with a registered source before startup.
func (e *Engine) RegisterKind(k KindSpec) error {
	_, knownSource := e.sources[k.SourceType]
	_, duplicate := e.kinds[k.Name]
	if e.frozen || duplicate || !knownSource || !validName.MatchString(k.Name) ||
		!validName.MatchString(k.SourceType) || severityRank(k.Severity) == 0 ||
		k.HubLevel && k.SourceType != "hub" || k.Mandatory && !k.Point {
		return errors.New("invalid alert kind registration")
	}
	e.addKind(k)
	return nil
}

func (e *Engine) addKind(k KindSpec) {
	e.kinds[k.Name] = k
	e.order = append(e.order, k)
}

// Freeze completes the registration phase.
func (e *Engine) Freeze() { e.frozen = true }

// Kind returns a registered kind.
func (e *Engine) Kind(name string) (KindSpec, bool) {
	k, ok := e.kinds[name]
	return k, ok
}

// Source returns the resolver for a registered source.
func (e *Engine) Source(name string) (SourceResolver, bool) {
	resolver, ok := e.sources[name]
	return resolver, ok
}

// SetWake installs the nonblocking sender wake callback during wiring.
func (e *Engine) SetWake(wake func()) { e.wake = wake }

// Seed inserts the catalog's default rules for the hub and existing workspaces.
func (e *Engine) Seed(ctx context.Context) error {
	return e.db.Write(ctx, func(tx *db.Tx) error {
		if err := e.seedScope(ctx, tx, nil); err != nil {
			return err
		}
		ids, err := seedWorkspaces(ctx, tx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := e.seedScope(ctx, tx, &id); err != nil {
				return err
			}
		}
		return nil
	})
}

// SeedWorkspace is the transactional workspace creation hook.
func (e *Engine) SeedWorkspace(ctx context.Context, tx *db.Tx, w workspaces.Workspace) error {
	return e.seedScope(ctx, tx, &w.ID)
}

func (e *Engine) seedScope(ctx context.Context, tx *db.Tx, scope *string) error {
	for _, kind := range e.order {
		if kind.HubLevel == (scope == nil) {
			if err := seedRule(ctx, tx, scope, db.NewID(e.clock), kind); err != nil {
				return err
			}
		}
	}
	return nil
}

func severityRank(severity Severity) int {
	switch severity {
	case Info:
		return 1
	case Warning:
		return 2
	case Critical:
		return 3
	default:
		return 0
	}
}

func (e *Engine) validate(ctx context.Context, q db.Querier, event *Event, point bool) (KindSpec, bool, error) {
	k, ok := e.kinds[event.Kind]
	switch {
	case !ok || k.SourceType != event.SourceType:
		return k, false, fmt.Errorf("%w: kind and source do not match", ErrInvalidEvent)
	case severityRank(event.Severity) == 0:
		return k, false, fmt.Errorf("%w: unknown severity", ErrInvalidEvent)
	case (event.WorkspaceID == "") != (event.SourceType == "hub"):
		return k, false, fmt.Errorf("%w: source is in the wrong scope", ErrInvalidEvent)
	case k.Point != point:
		return k, false, fmt.Errorf("%w: operation is incompatible with the kind", ErrInvalidEvent)
	case len(event.SourceID) == 0 || len(event.SourceID) > 64 || len(event.DetailID) > 128:
		return k, false, fmt.Errorf("%w: invalid source identity length", ErrInvalidEvent)
	}
	prefix, active := "/admin/", true
	if event.WorkspaceID != "" {
		w, err := workspaces.ByID(ctx, q, event.WorkspaceID)
		if err != nil {
			return k, false, err
		}
		// A mandatory notice still reaches a suspended workspace: an admin can change its owner (S6-ADM-3, S6-ADM-5).
		prefix, active = "/w/"+w.Slug+"/", w.Status == workspaces.Active || k.Mandatory && w.Status == workspaces.Suspended
	}
	u, err := url.Parse(event.URL)
	if err != nil || !strings.HasPrefix(event.URL, prefix) || !strings.HasPrefix(path.Clean(u.Path)+"/", prefix) ||
		strings.Contains(u.Path, "\\") || len(event.URL) > 500 {
		return k, false, fmt.Errorf("%w: URL is outside the source scope", ErrInvalidEvent)
	}
	event.Reason = truncate(event.Reason, 500)
	event.SourceName = truncate(event.SourceName, 200)
	return k, active, nil
}

func scopeID(workspaceID string) *string {
	if workspaceID == "" {
		return nil
	}
	return &workspaceID
}

func dedupeKey(e Event) string {
	return e.SourceType + ":" + e.SourceID + ":" + e.DetailID + ":" + e.Kind
}

// Open records or updates a stateful incident in the caller's transaction.
func (e *Engine) Open(ctx context.Context, tx *db.Tx, event Event) error {
	k, active, err := e.validate(ctx, tx, &event, false)
	if err != nil || !active {
		return err
	}
	scope, key := scopeID(event.WorkspaceID), dedupeKey(event)
	i, err := openIncident(ctx, tx, scope, key)
	if err != nil {
		return err
	}
	if i.ID != "" {
		return e.observe(ctx, tx, scope, i, event, k)
	}
	before, err := recentIncidents(ctx, tx, event, key, tx.Now().Add(-floodWindow))
	if err != nil {
		return err
	}
	if before.same >= maxOpenings {
		return reopenIncident(ctx, tx, scope, before.last, event)
	}
	if flooded, err := e.flooded(ctx, tx, event, k, before.kind); err != nil || flooded {
		return err
	}
	i, inserted, err := e.insert(ctx, tx, scope, event, key, false)
	if err != nil {
		return err
	}
	if inserted {
		return e.queue(ctx, tx, scope, i, k, "opened")
	}
	i, err = openIncident(ctx, tx, scope, key)
	if err != nil {
		return err
	}
	if i.ID == "" {
		return fmt.Errorf("%w: open key cannot be assigned to this scope", ErrInvalidEvent)
	}
	return e.observe(ctx, tx, scope, i, event, k)
}

func (e *Engine) insert(ctx context.Context, tx *db.Tx, scope *string, event Event, key string, point bool) (incident, bool, error) {
	r, err := matchRule(ctx, tx, scope, event)
	if err != nil {
		return incident{}, false, err
	}
	i := incident{Event: event, ID: db.NewID(e.clock), StartedMS: tx.Now().UnixMilli()}
	if r.ID != "" {
		i.RuleID = &r.ID
	}
	inserted, err := insertIncident(ctx, tx, scope, i, key, point)
	return i, inserted, err
}

func (e *Engine) observe(ctx context.Context, tx *db.Tx, scope *string, i incident, event Event, k KindSpec) error {
	if !sameSource(i, event) {
		return fmt.Errorf("%w: ambiguous open key", ErrInvalidEvent)
	}
	raised := severityRank(event.Severity) > severityRank(i.Severity)
	if !raised {
		event.Severity = i.Severity
	}
	if err := updateOpen(ctx, tx, scope, i.ID, event); err != nil || !raised {
		return err
	}
	i.Severity, i.Reason, i.Value = event.Severity, event.Reason, event.Value
	if i.Held == "opened" {
		return e.queue(ctx, tx, scope, i, k, "opened") // nobody has heard of the incident yet
	}
	return e.queue(ctx, tx, scope, i, k, "escalated")
}

func sameSource(i incident, event Event) bool {
	return i.SourceType == event.SourceType && i.SourceID == event.SourceID && i.DetailID == event.DetailID && i.Kind == event.Kind
}

// Resolve closes an open incident in the caller's transaction.
func (e *Engine) Resolve(ctx context.Context, tx *db.Tx, event Event) error {
	_, active, err := e.validate(ctx, tx, &event, false)
	if err != nil {
		return err
	}
	scope := scopeID(event.WorkspaceID)
	i, err := openIncident(ctx, tx, scope, dedupeKey(event))
	if err != nil || i.ID == "" {
		return err
	}
	if !sameSource(i, event) {
		return fmt.Errorf("%w: ambiguous open key", ErrInvalidEvent)
	}
	i.Reason = event.Reason
	return e.resolve(ctx, tx, scope, i, !active)
}

// ResolveAll closes the source's incidents when their scope is unambiguous.
func (e *Engine) ResolveAll(ctx context.Context, tx *db.Tx, sourceType, sourceID, reason string) error {
	scopes, err := openSourceScopes(ctx, tx, sourceType, sourceID)
	if err != nil || len(scopes) == 0 {
		return err
	}
	if len(scopes) != 1 {
		return fmt.Errorf("%w: source is present in multiple workspaces", ErrInvalidEvent)
	}
	scope := scopeID(scopes[0])
	silent := false
	if scope != nil {
		w, err := workspaces.ByID(ctx, tx, *scope)
		if err != nil {
			return err
		}
		silent = w.Status != workspaces.Active
	}
	incidents, err := openSource(ctx, tx, scope, sourceType, sourceID)
	if err != nil {
		return err
	}
	for _, i := range incidents {
		i.Reason = truncate(reason, 500)
		if err := e.resolve(ctx, tx, scope, i, silent); err != nil {
			return err
		}
	}
	return nil
}

// Notify records an independent point incident in the caller's transaction.
func (e *Engine) Notify(ctx context.Context, tx *db.Tx, event Event) error {
	k, active, err := e.validate(ctx, tx, &event, true)
	if err != nil || !active {
		return err
	}
	scope, key := scopeID(event.WorkspaceID), dedupeKey(event)
	before, err := recentIncidents(ctx, tx, event, key, tx.Now().Add(-floodWindow))
	if err != nil {
		return err
	}
	if flooded, err := e.flooded(ctx, tx, event, k, before.kind); err != nil || flooded {
		return err
	}
	i, _, err := e.insert(ctx, tx, scope, event, key, true)
	if err != nil {
		return err
	}
	return e.queue(ctx, tx, scope, i, k, "point")
}

var _ Opener = (*Engine)(nil)
