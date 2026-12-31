package errtrack

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	alertSpike = "error_spike"
	// An issue spikes with at least spikeFloor events in the last hour and spikeFactor times the average hour of the
	// day before (S24-SPK-2).
	spikeFloor  = 50
	spikeFactor = 10
	// spikePause is how long an issue stays quiet after an alert about a spike of it.
	spikePause = 6 * time.Hour
	// spikesPerProject is how many issues of a project may have an open alert at once: a bad deploy makes many spike.
	spikesPerProject = 20
)

// RegisterSpikes registers the job that looks for issues whose events jumped.
func (s *Service) RegisterSpikes(runner *jobs.Runner) error {
	return runner.Register(jobs.Job{
		Name: "errors_spikes", Schedule: jobs.Every(5 * time.Minute), Timeout: time.Minute, Run: s.checkSpikes,
	})
}

// issueHours are an issue's receipt counts around now, from whole clock hours.
type issueHours struct {
	id, title, culprit, level string
	environments              []string
	lastAlert                 *int64
	// current is the running hour, previous the one before, day the 24 before the running one, oldest the one before
	// those.
	current, previous, day, oldest int64
}

// spike estimates the last 60 minutes and the average hour of the 24 hours before them, and reports whether the
// first is a spike. Of the clock hours at both ends it takes the share that lies inside.
func (h issueHours) spike(now time.Time) (last, usual int64, spiking bool) {
	share := 1 - now.Sub(now.Truncate(time.Hour)).Seconds()/3600
	hour := float64(h.current) + float64(h.previous)*share
	average := (float64(h.day) - float64(h.previous)*share + float64(h.oldest)*share) / 24
	return int64(math.Round(hour)), int64(math.Round(average)), hour >= max(spikeFloor, spikeFactor*average)
}

// spikeChange opens or resolves the alert about an issue.
type spikeChange struct {
	issue, reason string
	opens         bool
	last          int64
}

func (s *Service) checkSpikes(ctx context.Context) error {
	if s.alerts == nil {
		return nil
	}
	projects, err := maintenanceProjects(ctx, s.db.Reader(), "")
	if err != nil {
		return err
	}
	var failed []error
	for _, p := range projects {
		if !p.deleted {
			failed = append(failed, s.checkProjectSpikes(ctx, p.scope))
		}
	}
	return errors.Join(failed...)
}

func (s *Service) checkProjectSpikes(ctx context.Context, scope projectScope) error {
	// Most runs change nothing and need no write.
	if _, _, changes, err := s.spikeChanges(ctx, s.db.Reader(), scope); err != nil || len(changes) == 0 {
		return err
	}
	return s.db.WriteLow(db.WithOp(ctx, "errors_spikes"), func(tx *db.Tx) error {
		p, slug, changes, err := s.spikeChanges(ctx, tx, scope)
		if err != nil {
			return err
		}
		for _, c := range changes {
			event := alerting.Event{
				WorkspaceID: p.workspace, SourceType: alertSource, SourceID: p.id, DetailID: c.issue, SourceName: p.name,
				Kind: alertSpike, Severity: alerting.Warning, Reason: c.reason, Value: float64(c.last),
				URL: "/w/" + slug + "/errors/issues/" + c.issue, At: tx.Now(),
			}
			if !c.opens {
				err = s.alerts.Resolve(ctx, tx, event)
			} else if err = s.alerts.Open(ctx, tx, event); err == nil {
				err = setSpikeAlert(ctx, tx, scope, c.issue, tx.Now().UnixMilli())
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// openSpike is an open alert about an issue; unresolved tells whether the issue still is.
type openSpike struct {
	issue      string
	unresolved bool
}

func openSpikes(ctx context.Context, q db.Querier, scope projectScope) ([]openSpike, error) {
	details, err := alerting.OpenDetails(ctx, q, scope.workspace, alertSource, scope.project)
	if err != nil {
		return nil, err
	}
	var open []openSpike
	for _, d := range details {
		if d.Kind != alertSpike {
			continue
		}
		unresolved, err := issueUnresolved(ctx, q, scope, d.DetailID)
		if err != nil {
			return nil, err
		}
		open = append(open, openSpike{d.DetailID, unresolved})
	}
	return open, nil
}

// spikeChanges compares the project's spiking issues with its open alerts (S24-SPK-3) and also returns the project
// and the slug of its workspace.
func (s *Service) spikeChanges(ctx context.Context, q db.Querier, scope projectScope) (projectRow, string, []spikeChange, error) {
	fail := func(err error) (projectRow, string, []spikeChange, error) { return projectRow{}, "", nil, err }
	p, err := readProject(ctx, q, scope)
	if errors.Is(err, db.ErrNotFound) {
		return fail(nil)
	}
	if err != nil {
		return fail(err)
	}
	rules, err := s.alerts.EffectiveRules(ctx, q, scope.workspace, alertSource, scope.project, []string{alertSpike})
	if err != nil {
		return fail(err)
	}
	open, err := openSpikes(ctx, q, scope)
	enabled := rules[alertSpike].Enabled
	if err != nil || !enabled && len(open) == 0 {
		return fail(err)
	}
	w, err := workspaces.ByID(ctx, q, scope.workspace)
	if err != nil || w.Status != workspaces.Active {
		return fail(err)
	}
	if !enabled {
		var changes []spikeChange
		for _, o := range open {
			changes = append(changes, spikeChange{issue: o.issue, reason: "rule disabled"})
		}
		return p, w.Slug, changes, nil
	}
	now := s.clock.Now()
	hours, err := spikeCandidates(ctx, q, scope, now)
	if err != nil {
		return fail(err)
	}
	return p, w.Slug, compareSpikes(p, hours, open, now), nil
}

func compareSpikes(p projectRow, hours []issueHours, open []openSpike, now time.Time) []spikeChange {
	spiking := map[string]bool{}
	var found []spikeChange
	for _, h := range hours {
		last, usual, is := h.spike(now)
		if !is || !spikeQualifies(p, h) {
			continue
		}
		spiking[h.id] = true
		if h.lastAlert == nil || now.UnixMilli()-*h.lastAlert >= spikePause.Milliseconds() {
			found = append(found, spikeChange{issue: h.id, reason: spikeReason(p, h, last, usual), opens: true, last: last})
		}
	}
	var changes []spikeChange
	for _, o := range open {
		switch {
		case !o.unresolved:
			changes = append(changes, spikeChange{issue: o.issue, reason: "issue closed"})
		case !spiking[o.issue]:
			changes = append(changes, spikeChange{issue: o.issue, reason: "back to normal"})
		default:
			found = slices.DeleteFunc(found, func(c spikeChange) bool { return c.issue == o.issue })
		}
	}
	slices.SortStableFunc(found, func(a, b spikeChange) int { return cmp.Compare(b.last, a.last) })
	room := max(0, spikesPerProject-len(open)+len(changes))
	return append(changes, found[:min(room, len(found))]...)
}

// spikeQualifies applies the project's alert filters to the whole issue: its hourly counts know neither level nor
// environment.
func spikeQualifies(p projectRow, h issueHours) bool {
	return levelRank(h.level) >= levelRank(p.minAlertLevel) && (len(p.alertEnvs) == 0 ||
		slices.ContainsFunc(h.environments, func(name string) bool { return slices.Contains(p.alertEnvs, name) }))
}

// spikeReason names the issue by its place, and by its title only when the project puts error text into alerts
// (S4-ALR-5).
func spikeReason(p projectRow, h issueHours, last, usual int64) string {
	reason := fmt.Sprintf("%d events in the last hour, about %d an hour before", last, usual)
	if p.alertIncludeMessage {
		reason += " · " + alertPart(h.title)
	}
	if h.culprit != "" {
		reason += " · " + alertPart(h.culprit)
	}
	return reason
}
