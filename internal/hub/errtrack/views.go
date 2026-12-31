package errtrack

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// Issue exposes issue aggregates without its grouping fingerprint.
type Issue struct {
	ID                string   `json:"id"`
	ProjectID         string   `json:"project_id"`
	Title             string   `json:"title"`
	Culprit           string   `json:"culprit"`
	Level             string   `json:"level"`
	Platform          string   `json:"platform"`
	Status            string   `json:"status"`
	FirstSeen         int64    `json:"first_seen_ms"`
	LastSeen          int64    `json:"last_seen_ms"`
	EventCount        int64    `json:"event_count"`
	UserCount         int64    `json:"user_count"`
	Environments      []string `json:"environments"`
	FirstRelease      string   `json:"first_release"`
	LastRelease       string   `json:"last_release"`
	LastEnv           string   `json:"last_env"`
	LastReceived      int64    `json:"last_received_ms"`
	Resolved          *int64   `json:"resolved_ms"`
	ResolvedInRelease *string  `json:"resolved_in_release"`
	IgnoredUntil      *int64   `json:"ignored_until_ms"`
	IgnoreUntilCount  *int64   `json:"ignore_until_count"`
	Regressed         *int64   `json:"regressed_ms"`
	RegressionCount   int64    `json:"regression_count"`
}

func (i issueRow) view() Issue {
	return Issue{
		ID: i.id, ProjectID: i.projectID, Title: i.title, Culprit: i.culprit, Level: i.level,
		Platform: i.platform, Status: i.status, FirstSeen: i.firstSeen, LastSeen: i.lastSeen, EventCount: i.eventCount,
		UserCount: i.userCount, Environments: i.environments, FirstRelease: i.firstRelease, LastRelease: i.lastRelease,
		LastEnv: i.lastEnv, LastReceived: i.lastReceived, Resolved: i.resolved, ResolvedInRelease: i.resolvedInRelease,
		IgnoredUntil: i.ignoredUntil, IgnoreUntilCount: i.ignoreUntilCount, Regressed: i.regressed, RegressionCount: i.regressionCount,
	}
}

// IssueFilter selects one page of workspace issues.
type IssueFilter struct {
	Project, Status, Level, Environment string
	Release, Query                      string
	BeforeTime                          int64
	BeforeID                            string
	Limit                               int
}

// ListIssues validates the optional project scope before selecting its issues.
func (s *Service) ListIssues(ctx context.Context, workspace string, f IssueFilter) ([]Issue, error) {
	q := s.db.Reader()
	if f.Project != "" {
		if _, err := readProject(ctx, q, projectScope{workspace, f.Project}); err != nil {
			return nil, err
		}
	}
	return listIssues(ctx, q, workspace, f)
}

// GetIssue resolves an issue within a live project of the workspace.
func (s *Service) GetIssue(ctx context.Context, workspace, id string) (Issue, error) {
	i, err := workspaceIssue(ctx, s.db.Reader(), workspace, id)
	return i.view(), err
}

// IssueChanges describes a validated status transition.
type IssueChanges struct {
	Status        string
	InNextRelease bool
	IgnoreFor     *int64
	IgnoreCount   *int64
}

type issueAudit struct {
	ProjectID string               `json:"project_id"`
	Status    *valueChange[string] `json:"status,omitempty"`
}

// ChangeIssue applies and audits a status transition.
func (s *Service) ChangeIssue(ctx context.Context, tx *db.Tx, workspace, id string, x IssueChanges) (Issue, bool, error) {
	i, err := workspaceIssue(ctx, tx, workspace, id)
	if err != nil {
		return Issue{}, false, err
	}
	old := i.status
	i.status = x.Status
	i.resolved, i.ignoredUntil, i.ignoreUntilCount, i.resolvedInRelease = nil, nil, nil, nil
	now := tx.Now().UnixMilli()
	switch x.Status {
	case "resolved":
		if x.InNextRelease && i.lastRelease == "" {
			return Issue{}, false, &httpx.Error{
				Status: 400, Code: "validation", Message: "validation failed",
				Fields: httpx.FieldErrors{"in_next_release": {Code: "invalid", Message: "issue has no release"}},
			}
		}
		i.resolved = &now
		if x.InNextRelease {
			i.resolvedInRelease = &i.lastRelease
		}
	case "ignored":
		if x.IgnoreFor != nil {
			until := now + *x.IgnoreFor*1000
			i.ignoredUntil = &until
		}
		if x.IgnoreCount != nil {
			count := i.eventCount + *x.IgnoreCount
			i.ignoreUntilCount = &count
		}
	}
	if err := updateIssue(ctx, tx, projectScope{workspace, i.projectID}, i); err != nil {
		return Issue{}, false, err
	}
	err = auditIssue(ctx, tx, workspace, i, "error_issue.update", issueAudit{i.projectID, &valueChange[string]{From: old, To: i.status}})
	return i.view(), old != i.status, err
}

// RemoveIssue deletes an issue and audits the action in the same transaction.
func (s *Service) RemoveIssue(ctx context.Context, tx *db.Tx, workspace, id string) error {
	i, err := workspaceIssue(ctx, tx, workspace, id)
	if err != nil {
		return err
	}
	if err := s.DeleteIssue(ctx, tx, workspace, i.projectID, id); err != nil {
		return err
	}
	return auditIssue(ctx, tx, workspace, i, "error_issue.delete", issueAudit{ProjectID: i.projectID})
}

func auditIssue(ctx context.Context, tx *db.Tx, workspace string, i issueRow, action string, meta issueAudit) error {
	return access.Audit(ctx, tx, access.Entry{
		Action: action, WorkspaceID: &workspace,
		TargetType: "error_issue", TargetID: i.id, Meta: meta,
	})
}

// EventItem is the bounded list projection for stored events.
type EventItem struct {
	ID          string `json:"id"`
	TS          int64  `json:"ts_ms"`
	Received    int64  `json:"received_ms"`
	Level       string `json:"level"`
	Release     string `json:"release"`
	Environment string `json:"environment"`
	Message     string `json:"message"`
}

// EventDetail adds the issue ID to the stored normalized event.
type EventDetail struct {
	Event
	IssueID string `json:"issue_id"`
}

// ListEvents returns the issue's event metadata in descending timestamp and ID order.
func (s *Service) ListEvents(ctx context.Context, workspace, id string, before int64, beforeID string, limit int) ([]EventItem, error) {
	q := s.db.Reader()
	i, err := workspaceIssue(ctx, q, workspace, id)
	if err != nil {
		return nil, err
	}
	return listEvents(ctx, q, projectScope{workspace, i.projectID}, id, before, beforeID, limit)
}

// GetEvent fetches and decodes only the requested issue's stored event.
func (s *Service) GetEvent(ctx context.Context, workspace, issueID, eventID string) (EventDetail, error) {
	q := s.db.Reader()
	i, err := workspaceIssue(ctx, q, workspace, issueID)
	if err != nil {
		return EventDetail{}, err
	}
	e, err := readEvent(ctx, q, projectScope{workspace, i.projectID}, issueID, eventID)
	if err != nil {
		return EventDetail{}, err
	}
	var detail EventDetail
	data, err := decodeStored(e.data)
	if err != nil {
		return detail, err
	}
	// Numbers stay json.Number, as stored at ingest: a float64 would round integers past 2^53 (S4-NRM-1).
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	err = dec.Decode(&detail.Event)
	detail.IssueID = issueID
	return detail, err
}

// Histogram contains equally spaced hourly buckets, including empty hours.
type Histogram struct {
	Step int     `json:"step_s"`
	TS   []int64 `json:"ts_ms"`
	N    []int64 `json:"n"`
}

// Histogram returns the last hours of receipt counts ending in the current hour.
func (s *Service) Histogram(ctx context.Context, workspace, id string, hours int) (Histogram, error) {
	q := s.db.Reader()
	i, err := workspaceIssue(ctx, q, workspace, id)
	if err != nil {
		return Histogram{}, err
	}
	out := emptyHistogram(s.clock.Now(), hours)
	err = fillHistogram(ctx, q, projectScope{workspace, i.projectID}, id, out)
	return out, err
}

// emptyHistogram returns the zero buckets of the last hours, the current one last.
func emptyHistogram(now time.Time, hours int) Histogram {
	start := now.Truncate(time.Hour).Unix() - int64(hours-1)*3600
	out := Histogram{Step: 3600, TS: make([]int64, hours), N: make([]int64, hours)}
	for n := range hours {
		out.TS[n] = (start + int64(n)*3600) * 1000
	}
	return out
}

// span returns the first and the last bucket in Unix seconds, as the count tables store them.
func (h Histogram) span() (start, end int64) {
	return h.TS[0] / 1000, h.TS[len(h.TS)-1] / 1000
}

// ProjectHistograms returns the last 24 hours of the requested projects by ID (S4-API-16).
func (s *Service) ProjectHistograms(ctx context.Context, workspace string, ids []string) (map[string]Histogram, error) {
	now := s.clock.Now()
	out := make(map[string]Histogram, len(ids))
	for _, id := range ids {
		out[id] = emptyHistogram(now, 24)
	}
	found, err := fillProjectHistograms(ctx, s.db.Reader(), workspace, ids, out)
	if err == nil && found != len(out) {
		err = db.ErrNotFound
	}
	return out, err
}

// TestEventResult identifies the synthetic report and the issue that received it.
type TestEventResult struct {
	EventID string `json:"event_id"`
	IssueID string `json:"issue_id"`
}

// TestEvent sends a synthetic report through the usual issue transaction.
func (s *Service) TestEvent(ctx context.Context, authz *access.Service, workspace, id string) (TestEventResult, error) {
	p, err := readProject(ctx, s.db.Reader(), projectScope{workspace, id})
	if err != nil {
		return TestEventResult{}, err
	}
	if p.paused {
		return TestEventResult{}, pausedState()
	}
	auth := authenticatedProject{p, s.clock.Now()}
	// The normalized event receives a fresh event ID because the synthetic payload has none.
	event, err := s.prepare([]byte(`{"level":"error","platform":"other","exception":{"values":[{"type":"WatchetTestEvent","value":"This is a test event sent from watchet"}]},"fingerprint":["watchet-test-event"]}`), "", auth, netip.Addr{})
	if err != nil {
		return TestEventResult{}, err
	}
	issueID, err := s.commitWithCheck(ctx, auth, []preparedEvent{event}, dropCounts{}, func(tx *db.Tx) (projectRow, error) {
		if err := authz.Require(ctx, tx, "errors.manage", workspace); err != nil {
			return projectRow{}, err
		}
		p, err := readProject(ctx, tx, p.scope())
		if err == nil && p.paused {
			err = pausedState()
		}
		return p, err
	})
	return TestEventResult{event.event.ID, issueID}, err
}

func pausedState() error {
	return &httpx.Error{Status: http.StatusConflict, Code: "invalid_state", Message: "project is paused"}
}

type dashboardSummary struct {
	Unresolved int64            `json:"unresolved"`
	New        int64            `json:"new_24h"`
	Latest     []dashboardIssue `json:"latest"`
}

type dashboardIssue struct {
	IssueID   string `json:"issue_id"`
	ProjectID string `json:"project_id"`
	Project   string `json:"project"`
	Title     string `json:"title"`
	LastSeen  int64  `json:"last_seen_ms"`
}

// Dashboard reports unresolved and newly observed errors in a workspace.
func (s *Service) Dashboard(ctx context.Context, workspace string) (any, error) {
	return dashboard(ctx, s.db.Reader(), workspace, s.clock.Now())
}

// WriteMetrics writes the fixed error ingest counters and storage gauge.
func (s *Service) WriteMetrics(w io.Writer) {
	for i, label := range []string{"accepted", "dropped", "rate_limited", "rejected"} {
		fmt.Fprintf(w, "watchet_ingest_events_total{status=%q} %d\n", label, s.counts[i].Load())
	}
	fmt.Fprintf(w, "watchet_ingest_requests_in_flight %d\n", s.inFlight.Load())
	ctx, cancel := clock.WithTimeout(context.Background(), s.clock, time.Second)
	defer cancel()
	if n, err := totalStored(ctx, s.db.Reader()); err == nil {
		fmt.Fprintf(w, "watchet_error_stored_bytes %d\n", n)
	}
}

// ReportLimits adds global and project bucket rejections to self metrics.
func (s *Service) ReportLimits(out map[string]uint64) {
	s.globalRate.Report(out)
	out["errors_project"] = s.projectRejected.Load()
}
