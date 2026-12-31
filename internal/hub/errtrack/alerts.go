package errtrack

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	alertSource     = "error_project"
	alertNewIssue   = "error_new_issue"
	alertRegression = "error_regression"
	digestLimit     = 20
	digestWindow    = 10 * time.Minute
)

// RegisterAlerts registers error project point alerts with the platform engine.
func (s *Service) RegisterAlerts(engine *alerting.Engine) error {
	if err := engine.RegisterSource(alertSource, alertProjectResolver{db: s.db}); err != nil {
		return err
	}
	for _, kind := range []string{alertNewIssue, alertRegression} {
		if err := engine.RegisterKind(alerting.KindSpec{
			Name: kind, SourceType: alertSource,
			Severity: alerting.Warning, Point: true, DefaultOn: true,
		}); err != nil {
			return err
		}
	}
	// A spike lasts and ends, so it is a state, and it is off until a project turns it on.
	if err := engine.RegisterKind(alerting.KindSpec{
		Name: alertSpike, SourceType: alertSource, Severity: alerting.Warning,
	}); err != nil {
		return err
	}
	s.alerts = engine
	return nil
}

type alertProjectResolver struct{ db *db.DB }

var _ alerting.Digester = alertProjectResolver{}

func (alertProjectResolver) Channels(context.Context, string) ([]string, error) { return nil, nil }

func (r alertProjectResolver) MutedUntil(ctx context.Context, id string) (time.Time, error) {
	stamp, err := projectMute(ctx, r.db.Reader(), id)
	if stamp == nil {
		return time.Time{}, err
	}
	return time.UnixMilli(*stamp), err
}

func (alertProjectResolver) Exists(ctx context.Context, q db.Querier, workspace, id string) (bool, error) {
	_, err := readProject(ctx, q, projectScope{workspace, id})
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Digest words the errors a maintenance window held back as one notice about their project (S20-ALR-5).
func (alertProjectResolver) Digest(ctx context.Context, q db.Querier, held []alerting.Event) (alerting.Event, error) {
	last := held[len(held)-1]
	w, err := workspaces.ByID(ctx, q, last.WorkspaceID)
	if err != nil {
		return alerting.Event{}, err
	}
	digest := last
	digest.DetailID, digest.Value = "", 0
	digest.URL = "/w/" + w.Slug + "/errors/" + last.SourceID
	issues, limit := make(map[string]bool, len(held)), ""
	for _, e := range held {
		if e.DetailID == "" { // the notice about the issue limit (S4-ALR-8); the 10-minute summary is never held
			limit = "; " + e.Reason
		} else {
			issues[e.DetailID] = true
		}
		if e.Kind == alertNewIssue {
			digest.Kind = alertNewIssue
		}
		if e.Severity == alerting.Critical {
			digest.Severity = alerting.Critical
		}
	}
	digest.Reason = fmt.Sprintf("%d new or returning errors during maintenance", len(issues)) + limit
	return digest, nil
}

// qualifies reports whether an event passes the project's level and environment filters (S4-ALR-2).
func qualifies(p projectRow, event Event) bool {
	return levelRank(event.Level) >= levelRank(p.minAlertLevel) &&
		(len(p.alertEnvs) == 0 || slices.Contains(p.alertEnvs, event.Environment))
}

func (s *Service) emitAlert(ctx context.Context, tx *db.Tx, p *projectRow, issue issueRow, event Event, kind string) error {
	if s.alerts == nil || kind == "" {
		return nil
	}
	w, err := workspaces.ByID(ctx, tx, p.workspace)
	if err != nil {
		return err
	}
	if w.Status != workspaces.Active {
		return nil
	}
	now := tx.Now()
	severity := alerting.Warning
	if event.Level == "fatal" {
		severity = alerting.Critical
	}
	alert := alerting.Event{
		WorkspaceID: p.workspace, SourceType: alertSource, SourceID: p.id, DetailID: issue.id,
		SourceName: p.name, Kind: kind, Severity: severity, Reason: alertReason(event, p.alertIncludeMessage),
		Value: float64(issue.eventCount), URL: "/w/" + w.Slug + "/errors/issues/" + issue.id, At: now,
	}
	full := issue.fingerprint == fallbackFingerprint
	if full {
		alert.DetailID, alert.URL = "", "/w/"+w.Slug+"/errors/"+p.id
		alert.Reason = fmt.Sprintf("The project reached its limit of %d issues; new kinds of errors are not reported until some are resolved, ignored or deleted", p.maxIssues)
	}
	rules, err := s.alerts.EffectiveRules(ctx, tx, p.workspace, alertSource, p.id, []string{kind})
	if err != nil {
		return err
	}
	// Notices a window holds back are counted after it, so none may drop out over the limit here.
	covered, err := s.alerts.Covered(ctx, tx, alert, now)
	if err != nil {
		return err
	}
	// The notice about the issue limit stays out of the digest too: a burst that fills the project would drop it.
	if full || covered || !rules[kind].Enabled || p.mutedUntil != nil && *p.mutedUntil > now.UnixMilli() {
		return s.alerts.Notify(ctx, tx, alert)
	}
	stamp := now.UnixMilli()
	if p.digestCount == 0 || stamp-p.digestWindow >= digestWindow.Milliseconds() {
		p.digestWindow, p.digestCount = stamp, 0
	}
	p.digestCount++
	if err := setDigest(ctx, tx, p.scope(), p.digestWindow, p.digestCount); err != nil {
		return err
	}
	if p.digestCount > digestLimit+1 {
		return nil
	}
	if p.digestCount == digestLimit+1 {
		alert.DetailID = ""
		alert.URL = "/w/" + w.Slug + "/errors/" + p.id
		alert.Reason = "More than 20 new or regressed issues in 10 minutes; the rest are not notified until the window ends"
	}
	return s.alerts.Notify(ctx, tx, alert)
}

// alertPart filters client data that leaves the hub in a message (S4-ALR-5).
func alertPart(value string) string { return cutBytes(maskContact(maskText(value, true)), 100) }

func alertReason(event Event, includeMessage bool) string {
	typ := "Message"
	if includeMessage {
		typ = event.Title
	} else if len(event.Exceptions) > 0 {
		typ = firstString(event.Exceptions[len(event.Exceptions)-1].Type, "Error")
	}
	reason := alertPart(typ)
	if event.Culprit != "" {
		reason += " at " + alertPart(event.Culprit)
	}
	if event.Environment != "" {
		reason += " · " + alertPart(event.Environment)
	}
	if event.Release != "" {
		reason += " · " + alertPart(event.Release)
	}
	return reason
}
