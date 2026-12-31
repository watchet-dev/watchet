package errtrack

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	hubBudget      = 1 << 30
	eventsPerIssue = 50
	floodThreshold = 100
	usersPerIssue  = 1000
	// evictBytes bounds what one event may push out. Only a project far over a lowered budget has more to delete, and
	// it gets under the budget with its next events.
	evictBytes = 1 << 20
	// hubFull is where the hub's budget counts as full: at it, new events keep the total just below the budget.
	hubFull = hubBudget - evictBytes
)

type preparedEvent struct {
	event       Event
	fingerprint string
	hash        *[16]byte
	data        []byte
}

// envelopeState is what the events of one envelope share inside its transaction.
type envelopeState struct {
	hubBytes int64
	drops    dropCounts
	// deletable is how many rows the envelope may still delete to make room for new issues and events (S4-ISS-9,
	// S4-STO-2).
	deletable int64
}

func (s *Service) prepare(payload []byte, fallbackID string, auth authenticatedProject, client netip.Addr) (preparedEvent, error) {
	e := normalize(payload, fallbackID, auth.received, auth.project.keepExtra)
	p := preparedEvent{event: e}
	if user := e.User; user != nil && (user.ID != "" || user.Email != "" || eventIP(user.IP, client).IsValid()) {
		if s.keys == nil {
			return preparedEvent{}, errors.New("error project keyring unavailable")
		}
		key, err := s.keys.Open(projectTable, hashKeyColumn, auth.project.id, auth.project.userHashKey)
		if err != nil {
			return preparedEvent{}, err
		}
		p.hash = eventUserHash(user, client, key)
		clear(key)
	}
	err := p.applyPrivacy(auth.project, client)
	return p, err
}

func (e *preparedEvent) applyPrivacy(p projectRow, client netip.Addr) error {
	scrub(&e.event, p, client)
	deriveLabels(&e.event)
	e.fingerprint = fingerprint(e.event)
	var err error
	e.data, err = encodeEvent(e.event)
	return err
}

func samePrivacy(a, b projectRow) bool {
	return a.ipMode == b.ipMode && a.scrubEnabled == b.scrubEnabled &&
		a.keepExtra == b.keepExtra && a.keepEmail == b.keepEmail
}

func (s *Service) commit(ctx context.Context, auth authenticatedProject, events []preparedEvent, drops dropCounts) (string, error) {
	return s.commitWithCheck(ctx, auth, events, drops, func(tx *db.Tx) (projectRow, error) {
		return s.recheck(ctx, tx, auth.project)
	})
}

func (s *Service) commitWithCheck(ctx context.Context, auth authenticatedProject, events []preparedEvent, drops dropCounts,
	check func(*db.Tx) (projectRow, error),
) (string, error) {
	if len(events) == 0 && drops == (dropCounts{}) {
		return "", nil
	}
	var issueID string
	err := s.db.WriteGrowth(db.WithOp(ctx, "errors.ingest"), func(tx *db.Tx) error {
		p, err := check(tx)
		if err != nil {
			return err
		}
		state := envelopeState{drops: drops, deletable: pruneLimit}
		if len(events) > 0 {
			state.hubBytes, err = totalStored(ctx, tx)
			if err != nil {
				return err
			}
		}
		before, counted := p.storedBytes, int64(0)
		for _, event := range events {
			if !samePrivacy(auth.project, p) {
				if err := event.applyPrivacy(p, netip.Addr{}); err != nil {
					return err
				}
			}
			id, err := s.recordEvent(ctx, tx, &p, event, &state)
			if err != nil {
				return err
			}
			if id != "" {
				counted++
			}
			if issueID == "" {
				issueID = id
			}
		}
		if counted > 0 {
			if err := recordActivity(ctx, tx, p.scope(), auth.received.UnixMilli(), counted); err != nil {
				return err
			}
		}
		if p.storedBytes != before {
			if err := setStoredBytes(ctx, tx, p.scope(), p.storedBytes); err != nil {
				return err
			}
		}
		if state.drops != (dropCounts{}) {
			return addDrops(ctx, tx, p.scope(), state.drops)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return issueID, nil
}

func (s *Service) recheck(ctx context.Context, tx *db.Tx, snapshot projectRow) (projectRow, error) {
	p, err := readProject(ctx, tx, snapshot.scope())
	if errors.Is(err, db.ErrNotFound) {
		return projectRow{}, invalidProject()
	}
	if err != nil {
		return projectRow{}, err
	}
	w, err := workspaces.ByID(ctx, tx, p.workspace)
	if err != nil {
		return projectRow{}, err
	}
	if w.Status != workspaces.Active || subtle.ConstantTimeCompare([]byte(p.publicKey), []byte(snapshot.publicKey)) != 1 {
		return projectRow{}, invalidProject()
	}
	if p.paused {
		return projectRow{}, limitedIngest(pauseRetry)
	}
	return p, nil
}

func (s *Service) recordEvent(ctx context.Context, tx *db.Tx, p *projectRow, prepared preparedEvent, state *envelopeState) (string, error) {
	e := prepared.event
	scope := p.scope()
	added, err := rememberEvent(ctx, tx, scope, e.ID, e.Received)
	if err != nil || !added {
		return "", err
	}
	exists, err := eventExists(ctx, tx, scope, e.ID)
	if err != nil || exists {
		return "", err
	}
	issue, newIssue, err := s.eventIssue(ctx, tx, p, prepared, state)
	if err != nil {
		return "", err
	}
	releaseSeen := int64(0)
	if e.Release != "" {
		if releaseSeen, err = rememberRelease(ctx, tx, scope, issue.id, e.Release, e.Received); err != nil {
			return "", err
		}
	}
	if newIssue {
		issue.pendingAlert = alertNewIssue
	} else if updateLifecycle(&issue, e, releaseSeen, tx.Now().UnixMilli()) {
		issue.pendingAlert = alertRegression
	}
	if issue.fingerprint == fallbackFingerprint {
		// New errors get no issue of their own now, so no alert either: say so once a day while they come (S4-ALR-8).
		first, err := firstOfDay(ctx, tx, scope, issue.id, e.Received)
		if err != nil {
			return "", err
		}
		if first {
			issue.pendingAlert = alertNewIssue
		}
	}
	// The alert waits on the issue for an event that passes the project's filters (S4-ALR-7).
	kind := ""
	if issue.status == "unresolved" && qualifies(*p, e) {
		kind, issue.pendingAlert = issue.pendingAlert, ""
	}
	applyAggregates(&issue, e)
	if prepared.hash != nil && issue.userCount < usersPerIssue {
		added, err := insertUserHash(ctx, tx, scope, issue.id, *prepared.hash)
		if err != nil {
			return "", err
		}
		if added {
			issue.userCount++
		}
	}
	if err := updateIssue(ctx, tx, scope, issue); err != nil {
		return "", err
	}
	count, err := incrementHour(ctx, tx, scope, issue.id, receiptHour(e.Received))
	if err != nil {
		return "", err
	}
	if count > floodThreshold {
		state.drops.flood++
	} else if err := storeEvent(ctx, tx, p, issue.id, prepared, state); err != nil {
		return "", err
	}
	return issue.id, s.emitAlert(ctx, tx, p, issue, e, kind)
}

// storeEvent keeps the event's detail. An issue keeps its newest events only; at a full budget the project's oldest
// events make room too. The event is dropped only when the project has too few older events to free its size (S4-STO-2).
func storeEvent(ctx context.Context, tx *db.Tx, p *projectRow, issueID string, prepared preparedEvent, state *envelopeState) error {
	e, scope := prepared.event, p.scope()
	if err := insertEvent(ctx, tx, scope, issueID, eventRow{
		id: e.ID, level: e.Level, release: e.Release,
		environment: e.Environment, message: e.Title, ts: e.TS, received: e.Received, data: prepared.data,
	}); err != nil {
		return err
	}
	trimmed, err := trimIssueEvents(ctx, tx, scope, issueID)
	if err != nil {
		return err
	}
	grown := int64(len(prepared.data)) - trimmed
	over := max(p.storedBytes+grown-int64(p.budgetMiB)<<20, state.hubBytes+grown-hubBudget)
	if over > 0 {
		freed, rows, err := evictEvents(ctx, tx, scope, e.Received, min(over, evictBytes), min(over, grown), state.deletable)
		if err != nil {
			return err
		}
		if freed < min(over, grown) {
			if err := deleteEvent(ctx, tx, scope, e.ID); err != nil {
				return err
			}
			grown = -trimmed
			state.drops.budget++
		}
		grown -= freed
		state.deletable -= rows
	}
	p.storedBytes += grown
	state.hubBytes += grown
	return nil
}

// receiptHour is the start of the hour, in Unix seconds, that counts an event received at ms.
func receiptHour(ms int64) int64 {
	return time.UnixMilli(ms).Truncate(time.Hour).Unix()
}

func (s *Service) eventIssue(ctx context.Context, tx *db.Tx, p *projectRow, prepared preparedEvent, state *envelopeState) (issueRow, bool, error) {
	scope := p.scope()
	issue, err := readIssueFingerprint(ctx, tx, scope, prepared.fingerprint)
	if !errors.Is(err, db.ErrNotFound) {
		return issue, false, err
	}
	fp := prepared.fingerprint
	e := prepared.event
	title, culprit := e.Title, e.Culprit
	if fp != fallbackFingerprint {
		room, err := makeRoom(ctx, tx, p, e.Received, state)
		if err != nil {
			return issue, false, err
		}
		if !room {
			fp = fallbackFingerprint
			issue, err = readIssueFingerprint(ctx, tx, scope, fp)
			if !errors.Is(err, db.ErrNotFound) {
				return issue, false, err
			}
		}
	}
	if fp == fallbackFingerprint {
		title, culprit = "Too many issues", ""
	}
	issue = issueRow{
		id: db.NewID(s.clock), fingerprint: fp, title: title, culprit: culprit, level: e.Level,
		platform: e.Platform, status: "unresolved", firstSeen: e.TS, lastSeen: e.TS, lastReceived: e.Received,
	}
	return issue, true, insertIssue(ctx, tx, scope, issue)
}

// makeRoom reports whether the project may have one more issue. At the limit it deletes the resolved issue seen the
// longest ago, or else such an ignored one, never an open one (S4-ISS-9).
func makeRoom(ctx context.Context, tx *db.Tx, p *projectRow, received int64, state *envelopeState) (bool, error) {
	count, err := ordinaryIssues(ctx, tx, p.scope())
	if err != nil || count < int64(p.maxIssues) {
		return err == nil, err
	}
	for _, status := range []string{"resolved", "ignored"} {
		id, rows, err := oldestIssue(ctx, tx, p.scope(), status, received)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil || rows > state.deletable {
			return false, err
		}
		// The envelope writes the project's stored bytes once, after its events.
		bytes, err := deleteIssue(ctx, tx, p.scope(), id)
		if err != nil {
			return false, err
		}
		state.deletable -= rows
		p.storedBytes -= bytes
		state.hubBytes -= bytes
		return true, nil
	}
	return false, nil
}

// updateLifecycle reports whether the event regressed the issue. releaseSeen is when its release was first seen.
func updateLifecycle(issue *issueRow, e Event, releaseSeen, now int64) bool {
	switch issue.status {
	case "resolved":
		// The fallback issue holds many kinds of errors, so no event of it belongs to what was resolved.
		ordinary := issue.fingerprint != fallbackFingerprint
		if ordinary && e.Received-e.TS > time.Hour.Milliseconds() && e.TS < *issue.resolved {
			return false
		}
		// Only a release first seen after the resolve is a next one: others may still run beside each other.
		if ordinary && issue.resolvedInRelease != nil &&
			(e.Release == "" || e.Release == *issue.resolvedInRelease || releaseSeen <= *issue.resolved) {
			return false
		}
		issue.status = "unresolved"
		issue.resolved, issue.resolvedInRelease = nil, nil
		issue.regressed = &now
		issue.regressionCount++
		return true
	case "ignored":
		if issue.ignoredUntil != nil && *issue.ignoredUntil <= now || issue.ignoreUntilCount != nil && issue.eventCount+1 >= *issue.ignoreUntilCount {
			issue.status = "unresolved"
			issue.ignoredUntil, issue.ignoreUntilCount = nil, nil
		}
	}
	return false
}

func applyAggregates(issue *issueRow, e Event) {
	issue.eventCount++
	issue.firstSeen = min(issue.firstSeen, e.TS)
	issue.lastSeen = max(issue.lastSeen, e.TS)
	issue.lastReceived = max(issue.lastReceived, e.Received)
	if levelRank(e.Level) > levelRank(issue.level) {
		issue.level = e.Level
	}
	if e.Release != "" {
		issue.firstRelease = firstString(issue.firstRelease, e.Release)
		issue.lastRelease = e.Release
	}
	issue.lastEnv = e.Environment
	if len(issue.environments) < 10 && !slices.Contains(issue.environments, e.Environment) {
		issue.environments = append(issue.environments, e.Environment)
	}
}

func ingestErrorStatus(err error) int {
	var response *httpx.Error
	if errors.As(err, &response) {
		return response.Status
	}
	return http.StatusInternalServerError
}

func (s *Service) commitError(scope projectScope, err error) error {
	switch {
	case errors.Is(err, db.ErrDiskLow):
		err = limitedIngest(pauseRetry)
	case errors.Is(err, db.ErrBusy), errors.Is(err, context.DeadlineExceeded):
		err = limitedIngest(slotRetry)
	}
	switch ingestErrorStatus(err) {
	case http.StatusForbidden:
		s.counts[rejected].Add(1)
	case http.StatusTooManyRequests:
		s.counts[rateLimited].Add(1)
		s.recordDrop(scope, dropCounts{rate: 1})
	default:
		err = ingestInternal()
	}
	return err
}
