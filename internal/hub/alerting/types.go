// Package alerting records incidents and queues their notifications inside the caller's transaction.
package alerting

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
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
}

// SourceResolver gives routing, mute and existence data for the sources of one type.
type SourceResolver interface {
	Channels(ctx context.Context, sourceID string) ([]string, error)
	MutedUntil(ctx context.Context, sourceID string) (time.Time, error)
	Exists(ctx context.Context, q db.Querier, workspaceID, sourceID string) (bool, error)
}
