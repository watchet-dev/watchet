// Package alerting records incidents and queues their notifications inside the caller's transaction.
package alerting

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// Severity ranks an incident: info < warning < critical.
type Severity string

// Severities in rising order.
const (
	Info     Severity = "info"
	Warning  Severity = "warning"
	Critical Severity = "critical"
)

// Event is one observation reported by a feature.
type Event struct {
	WorkspaceID string // owning workspace; empty only for SourceType "hub"
	SourceType  string // registered source type
	SourceID    string // parent row id (site, server, project, job)
	DetailID    string // optional sub-object; part of the dedupe key only
	SourceName  string
	Kind        string // registered kind, = alert_rules.kind
	Severity    Severity
	Reason      string // short, at most 500 bytes kept
	Value       float64
	URL         string // SPA path, "/w/<slug>/…" or "/admin/…" for hub events
	At          time.Time
}

// Opener is what features call; every method runs inside the caller's write transaction.
type Opener interface {
	Open(ctx context.Context, tx *db.Tx, e Event) error
	Resolve(ctx context.Context, tx *db.Tx, e Event) error
	ResolveAll(ctx context.Context, tx *db.Tx, sourceType, sourceID, reason string) error
	Notify(ctx context.Context, tx *db.Tx, e Event) error
}

// KindSpec registers one alert kind.
type KindSpec struct {
	Name       string
	SourceType string
	Severity   Severity
	Point      bool
	DefaultOn  bool
	Threshold  float64
	DurationS  int
	HubLevel   bool
	Mandatory  bool
	Relay      bool // about a channel: sent by one other channel that works (S1-OUT-10)
}

// SourceResolver gives routing, mute and existence data for the sources of one type.
type SourceResolver interface {
	Channels(ctx context.Context, sourceID string) ([]string, error)
	MutedUntil(ctx context.Context, sourceID string) (time.Time, error)
	Exists(ctx context.Context, q db.Querier, workspaceID, sourceID string) (bool, error)
}

// CoveredSource is a SourceResolver whose sources a maintenance window can cover by their objects: a window holds a
// source's alerts when it covers all of them. Only a window of the whole workspace covers the sources of a resolver
// without it (S20-ALR-2).
type CoveredSource interface {
	Covering(ctx context.Context, q db.Querier, workspaceID, sourceID string) ([]windows.Object, error)
}

// Rechecker is a SourceResolver that looks at a source again after a maintenance window, before its held alert goes
// out. Recheck reports whether the source was observed after that time, and asks for a check when it was not
// (S20-ALR-4).
type Rechecker interface {
	Recheck(ctx context.Context, tx *db.Tx, workspaceID, sourceID string, after time.Time) (bool, error)
}

// Digester is a SourceResolver that words the single notices a window held about one source as one event
// (S20-ALR-5).
type Digester interface {
	Digest(ctx context.Context, q db.Querier, held []Event) (Event, error)
}
