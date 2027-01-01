package sites

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/sites/domain"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	domainExpiry     = "domain_expiry"
	domainEvery      = time.Minute
	domainJobTimeout = 55 * time.Second
	// domainStoreTime is what the job keeps after its last lookup to store the answer before its timeout.
	domainStoreTime = 5 * time.Second
	domainRecheck   = 7 * 24 * time.Hour
	lookupKeep      = 30 * 24 * time.Hour
)

// Error codes of a target's domain evaluation besides the lookup failures of package domain (S12-API-1).
const (
	domainNoDate    = "no_date"
	domainNotFound  = "not_found"
	domainNotPublic = string(domain.NotPublic)
	domainNoService = string(domain.NoService)
)

// DomainLookup asks a registry about one name; the hub uses *domain.Client.
type DomainLookup interface {
	Lookup(ctx context.Context, name string) domain.Result
}

// UseDomainLookup replaces the registry client before Start. In-process tests use it to stay off the network.
func (s *Service) UseDomainLookup(l DomainLookup) { s.domains = l }

// RegisterJobs schedules the domain expiry lookups (S12-LKP-4) and the questions to silent name servers (S2-RUN-10).
func (s *Service) RegisterJobs(r *jobs.Runner) error {
	return errors.Join(
		r.Register(jobs.Job{Name: "domain_expiry", Schedule: jobs.Every(domainEvery), Timeout: domainJobTimeout, Run: s.checkDomains}),
		r.Register(jobs.Job{Name: "name_servers", Schedule: jobs.Every(30 * time.Second), Timeout: 10 * time.Second, Run: s.askNameServers}),
	)
}

type domainEval struct {
	domain  string
	expires *int64
	err     string
	checked *int64
}

func (e domainEval) equal(o domainEval) bool {
	return e.domain == o.domain && e.err == o.err && sameStamp(e.expires, o.expires) && sameStamp(e.checked, o.checked)
}

func sameStamp(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

type domainTarget struct {
	ws, slug, id, host string
	port               int
	current            domainEval
}

type domainChange struct {
	target domainTarget
	next   domainEval
	fresh  bool
}

type lookupRow struct {
	state, err        string
	expires           *int64
	checkedMS, nextMS int64
}

// checkDomains evaluates the targets against the shared answers, then asks the registries for the names that are
// due, one at a time, until nothing is due or the time is spent. A lookup gets a deadline that leaves time to store
// its answer, and defers a request that could not end before it (S12-LKP-5).
func (s *Service) checkDomains(ctx context.Context) error {
	lookupCtx, cancel := clock.WithTimeout(ctx, s.clock, domainJobTimeout-domainStoreTime)
	defer cancel()
	deferred := make(map[string]bool)
	var failed []error
	for {
		changes, due, err := s.planDomains(ctx, deferred)
		if err != nil {
			return errors.Join(append(failed, err)...)
		}
		applyErr := s.applyDomains(ctx, changes)
		asked := false
		for _, name := range due {
			if lookupCtx.Err() != nil {
				return errors.Join(append(failed, applyErr, ctx.Err())...)
			}
			result := s.domains.Lookup(lookupCtx, name)
			if lookupCtx.Err() != nil {
				return errors.Join(append(failed, applyErr, ctx.Err())...)
			}
			if result.State == domain.Deferred {
				deferred[name] = true
				continue
			}
			if err := s.storeLookup(ctx, name, result); err != nil {
				// The others go on; this name is asked again at the next run.
				failed = append(failed, fmt.Errorf("store a domain lookup: %w", err))
				deferred[name] = true
				continue
			}
			asked = true
		}
		if !asked {
			return errors.Join(append(failed, applyErr)...)
		}
	}
}

func (s *Service) planDomains(ctx context.Context, deferred map[string]bool) ([]domainChange, []string, error) {
	q := s.db.Reader()
	targets, err := domainTargets(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	candidates := make([][]string, len(targets))
	var names []string
	for i, target := range targets {
		candidates[i] = domain.Candidates(target.host)
		names = append(names, candidates[i]...)
	}
	rows, err := readLookups(ctx, q, names)
	if err != nil {
		return nil, nil, err
	}
	now := s.clock.Now().UnixMilli()
	var changes []domainChange
	var due []string
	queued := make(map[string]bool)
	for i, target := range targets {
		next, fresh, ready, needed := resolveDomain(candidates[i], rows, now)
		for _, name := range needed {
			if !deferred[name] && !queued[name] {
				queued[name] = true
				due = append(due, name)
			}
		}
		if !ready {
			continue
		}
		if next.checked == nil {
			// A name no registry is asked about keeps the time it was first skipped.
			next.checked = target.current.checked
			if next.checked == nil || target.current.err != next.err {
				next.checked = &now
			}
		}
		if !next.equal(target.current) {
			changes = append(changes, domainChange{target: target, next: next, fresh: fresh})
		}
	}
	return changes, due, nil
}

// resolveDomain walks a target's names, longest first, over the cached answers (S12-LKP-1). It returns the
// evaluation, whether it rests on an error-free date (fresh), whether it is known at all, and the names to ask.
func resolveDomain(names []string, rows map[string]lookupRow, now int64) (domainEval, bool, bool, []string) {
	if len(names) == 0 {
		return domainEval{err: domainNotPublic}, false, true, nil
	}
	var due []string
	var latest int64
	for _, name := range names {
		row, found := rows[name]
		if !found {
			return domainEval{}, false, false, append(due, name)
		}
		if row.nextMS <= now {
			due = append(due, name)
		}
		latest = max(latest, row.checkedMS)
		checked := latest
		switch row.state {
		case "absent":
			continue
		case "pending":
			return domainEval{err: row.err, checked: &checked}, false, true, due
		case "registered":
			eval := domainEval{domain: name, expires: row.expires, err: row.err, checked: &checked}
			if eval.err == "" && eval.expires == nil {
				eval.err = domainNoDate
			}
			return eval, row.err == "" && row.expires != nil, true, due
		default:
			return domainEval{err: row.state, checked: &checked}, false, true, due
		}
	}
	return domainEval{err: domainNotFound, checked: &latest}, false, true, due
}

// applyDomains stores the changed evaluations; a known date opens or escalates the target's alert in the same
// transaction, and only a fresh one resolves it (S12-ALR-1 to S12-ALR-3).
func (s *Service) applyDomains(ctx context.Context, changes []domainChange) error {
	name := func(c domainChange) string { return "domain of site target " + c.target.id }
	return jobs.Each(ctx, changes, name, func(ctx context.Context, change domainChange) error {
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.applyDomain(ctx, tx, change) })
	})
}

func (s *Service) applyDomain(ctx context.Context, tx *db.Tx, change domainChange) error {
	t := change.target
	eligible, err := domainEligible(ctx, tx, t.ws, t.id, t.host)
	if err != nil || !eligible {
		return err
	}
	if err := saveDomain(ctx, tx, t.ws, t.id, change.next); err != nil || change.next.expires == nil {
		return err
	}
	cfg, err := settings.Get(ctx, tx)
	if err != nil {
		return err
	}
	action := domainAction(change.next.domain, *change.next.expires, s.clock.Now(), cfg.DomainWarnD, cfg.DomainCritD)
	if !change.fresh && !action.open {
		return nil
	}
	if !action.open && change.next.domain == t.current.domain && sameStamp(change.next.expires, t.current.expires) {
		action.reason = thresholdCleared
	}
	target := SSLTarget{ID: t.id, Host: t.host, Port: t.port}
	return applyAlert(ctx, tx, s.engine, action.open, sslEvent(t.ws, t.slug, target, action))
}

func domainAction(name string, expiresMS int64, now time.Time, warn, crit int) alertAction {
	days := certificateDaysLeft(expiresMS, now.UnixMilli())
	date := time.UnixMilli(expiresMS).UTC().Format(time.DateOnly)
	reason := fmt.Sprintf("%s expires in %d days (%s)", name, days, date)
	if days < 0 {
		reason = fmt.Sprintf("%s expired on %s", name, date)
	}
	if days > int64(warn) {
		return alertAction{kind: domainExpiry, severity: alerting.Warning, reason: reason}
	}
	severity := alerting.Warning
	if days <= int64(crit) {
		severity = alerting.Critical
	}
	return alertAction{open: true, kind: domainExpiry, severity: severity, value: float64(days), reason: reason}
}

// storeLookup records an answer for every target to share (S12-LKP-4); a failure keeps the last answer and backs
// off (S12-LKP-6).
func (s *Service) storeLookup(ctx context.Context, name string, result domain.Result) error {
	now := s.clock.Now()
	return s.db.Write(ctx, func(tx *db.Tx) error {
		switch result.State {
		case domain.Failed:
			return storeLookupFailure(ctx, tx, name, result.Error, now.UnixMilli())
		case domain.Registered:
			var expires *int64
			if !result.Expires.IsZero() {
				stamp := result.Expires.UnixMilli()
				expires = &stamp
			}
			return storeLookupAnswer(ctx, tx, name, string(result.State), result.Source, expires, now.UnixMilli(), nextDaily(name, now).UnixMilli())
		default:
			return storeLookupAnswer(ctx, tx, name, string(result.State), result.Source, nil, now.UnixMilli(), now.Add(domainRecheck).UnixMilli())
		}
	})
}

// nextDaily is the name's own time of day at least 12 hours ahead, so the lookups of many names spread over the
// day and each name is asked every 24 hours once settled.
func nextDaily(name string, now time.Time) time.Time {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	slot := time.Duration(h.Sum32()%86400) * time.Second
	earliest := now.Add(12 * time.Hour)
	next := earliest.UTC().Truncate(24 * time.Hour).Add(slot)
	if next.Before(earliest) {
		next = next.Add(24 * time.Hour)
	}
	return next
}

// syncDomainCheck resolves the alert of a target whose domain check stopped and clears its evaluation, so a
// check that starts again is evaluated anew (S12-CFG-3).
func (s *Service) syncDomainCheck(ctx context.Context, tx *db.Tx, ws, id string) error {
	target, err := readTarget(ctx, tx, ws, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil || target.Enabled && target.DomainOn {
		return err
	}
	workspace, err := workspaces.ByID(ctx, tx, ws)
	if err != nil {
		return err
	}
	off := alertAction{kind: domainExpiry, severity: alerting.Warning, reason: "domain check off"}
	if err := s.engine.Resolve(ctx, tx, sslEvent(ws, workspace.Slug, target, off)); err != nil {
		return err
	}
	return clearDomainCheck(ctx, tx, ws, id)
}

func (s *Service) pruneLookups(ctx context.Context, now time.Time) error {
	return s.db.WriteLow(ctx, func(tx *db.Tx) error {
		return deleteLookups(ctx, tx, now.Add(-lookupKeep).UnixMilli())
	})
}
