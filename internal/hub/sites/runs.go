package sites

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

type confirmation struct {
	mu      sync.Mutex
	clock   clock.Clock
	confirm func(context.Context) bool
	current *confirmCall
}

type confirmCall struct {
	done   chan struct{}
	online bool
}

func (g *confirmation) online(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	ctx, cancel := clock.WithTimeout(ctx, g.clock, 4*time.Second)
	defer cancel()
	g.mu.Lock()
	call := g.current
	if call == nil {
		call = &confirmCall{done: make(chan struct{})}
		g.current = call
		probeCtx, done := clock.WithTimeout(context.WithoutCancel(ctx), g.clock, 4*time.Second)
		go g.run(probeCtx, done, call)
	}
	g.mu.Unlock()
	select {
	case <-call.done:
		return call.online && ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

func (g *confirmation) run(ctx context.Context, cancel context.CancelFunc, call *confirmCall) {
	defer cancel()
	call.online = g.confirm(ctx) && ctx.Err() == nil
	g.mu.Lock()
	defer g.mu.Unlock()
	g.current = nil
	close(call.done)
}

func needsRetry(trigger schedule.Trigger, res resultOutcome) bool {
	return trigger == schedule.Scheduled && res.disposition == applied && !res.check.OK && res.status != down
}

func (s *Service) run(ctx context.Context, key schedule.Key, trigger schedule.Trigger) (any, error) {
	scope := s.scope(key)
	if scope.workspace == "" {
		return resultOutcome{disposition: resultDropped}, nil
	}
	source, id, _ := strings.Cut(string(key), ":")
	if source != "site" {
		return nil, errors.New("TLS inspection unavailable")
	}
	site, err := readSite(ctx, s.db.Reader(), scope.workspace, id)
	if errors.Is(err, db.ErrNotFound) {
		return resultOutcome{disposition: resultDropped}, nil
	}
	if err != nil {
		return nil, err
	}
	if site.Paused {
		return resultOutcome{disposition: resultDropped, status: paused}, nil
	}
	if trigger == schedule.Retry && (schedule.Token(ctx) != site.ConfigRev || site.ConsecutiveFails == 0) {
		return resultOutcome{disposition: resultDropped}, nil
	}
	r, err := s.probeRequest(scope.workspace, site)
	if err != nil {
		return nil, err
	}
	res := s.probe.Check(ctx, r)
	s.log.DebugContext(ctx, "check done", "id", id, "ts_ms", res.StartMS)
	offline := !res.OK && !s.confirm.online(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	done, err := s.writer.add(ctx, resultInput{
		workspace: scope.workspace, id: id, rev: site.ConfigRev,
		trigger: int(trigger), offline: offline, http: res,
	})
	if err != nil {
		return nil, err
	}
	var result resultCompletion
	select {
	case result = <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if result.err != nil {
		return nil, result.err
	}
	out := result.outcome
	s.recordCompletion(trigger, out)
	if needsRetry(trigger, out) {
		s.scheduler.After(key, 5*time.Second, schedule.Retry, site.ConfigRev) //nolint:contextcheck // The retry belongs to the schedule after this run returns.
	}
	return out, nil
}

func (s *Service) recordCompletion(trigger schedule.Trigger, out resultOutcome) {
	if trigger == schedule.Scheduled {
		s.scopesMu.Lock()
		s.lastScheduled = s.clock.Now()
		s.scopesMu.Unlock()
	}
	var i int
	switch {
	case out.disposition == storedUncounted:
		i = 2
	case out.disposition != applied:
		return
	case !out.check.OK:
		i = 1
	}
	s.metrics.mu.Lock()
	s.metrics.checks[i]++
	s.metrics.mu.Unlock()
}

func (s *Service) probeRequest(workspace string, site Site) (probe.Request, error) {
	status, err := probe.ParseStatusSet(site.ExpectedStatus)
	if err != nil {
		return probe.Request{}, err
	}
	var headers map[string]string
	if site.headerEnvelope != "" {
		raw, err := s.keys.Open("sites", "headers", site.ID, site.headerEnvelope)
		if err != nil {
			return probe.Request{}, err
		}
		defer clear(raw)
		if err := json.Unmarshal(raw, &headers); err != nil {
			return probe.Request{}, errors.New("invalid encrypted header object")
		}
	}
	return probe.Request{
		WorkspaceID: workspace, URL: site.URL, Method: site.Method, Body: []byte(site.Body), Headers: headers,
		Timeout: time.Duration(site.TimeoutMS) * time.Millisecond, ExpectedStatus: status,
		Keyword: site.Keyword, KeywordMode: site.KeywordMode, FollowRedirects: site.FollowRedirects, InsecureTLS: site.InsecureTLS,
	}, nil
}
