package sites

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/domain"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

// confirmation shares one netcheck probe between failed runs. Its 4 s budget is real time, like a socket deadline:
// a fake clock in scenario tests outran the probe under -race and stored failures as `hub offline`.
type confirmation struct {
	mu      sync.Mutex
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
	ctx, cancel := clock.WithTimeout(ctx, clock.Real(), 4*time.Second)
	defer cancel()
	g.mu.Lock()
	call := g.current
	if call == nil {
		call = &confirmCall{done: make(chan struct{})}
		g.current = call
		probeCtx, done := clock.WithTimeout(context.WithoutCancel(ctx), clock.Real(), 4*time.Second)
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
	if source == "ssl" {
		return s.runTLS(ctx, scope, id, trigger)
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
	res, err := s.checkSite(ctx, scope.workspace, site)
	if err != nil {
		return nil, err
	}
	// A check the hub could not make has nothing to confirm: its result is stored uncounted (S2-RUN-7, S11-PNG-3).
	offline := !res.OK && !probe.Unavailable(res.Error) && !s.confirm.online(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Logged once the result is complete (after the connectivity confirm) and goes to the writer.
	s.log.DebugContext(ctx, "check done", "id", id, "ts_ms", res.StartMS)
	out, err := s.commitResult(ctx, resultInput{
		workspace: scope.workspace, id: id, rev: site.ConfigRev,
		trigger: int(trigger), offline: offline, http: res,
	})
	if err != nil {
		return nil, err
	}
	s.recordCompletion(trigger, out)
	if needsRetry(trigger, out) {
		s.scheduler.After(key, 5*time.Second, schedule.Retry, site.ConfigRev) //nolint:contextcheck // The retry belongs to the schedule after this run returns.
	}
	return out, nil
}

func (s *Service) runTLS(ctx context.Context, scope checkScope, id string, trigger schedule.Trigger) (resultOutcome, error) {
	target, err := readTarget(ctx, s.db.Reader(), scope.workspace, id)
	if errors.Is(err, db.ErrNotFound) || err == nil && (!target.Enabled || trigger == schedule.Scheduled && scope.interval == 0) {
		return resultOutcome{disposition: resultDropped}, nil
	}
	if err != nil {
		return resultOutcome{}, err
	}
	observation := s.tls.Check(ctx, scope.workspace, target.Host, target.Port)
	offline := !observation.Connected && !s.confirm.online(ctx)
	if ctx.Err() != nil {
		return resultOutcome{}, ctx.Err()
	}
	return s.commitResult(ctx, resultInput{workspace: scope.workspace, id: id, rev: target.Rev, tls: &observation, offline: offline})
}

func (s *Service) commitResult(ctx context.Context, row resultInput) (resultOutcome, error) {
	done, err := s.writer.add(ctx, row)
	if err != nil {
		return resultOutcome{}, err
	}
	select {
	case result := <-done:
		return result.outcome, result.err
	case <-ctx.Done():
		return resultOutcome{}, ctx.Err()
	}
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

// checkSite runs the probe of the site's type.
func (s *Service) checkSite(ctx context.Context, workspace string, site Site) (probe.Result, error) {
	if site.Type != typeHTTP {
		return s.rawCheck(ctx, workspace, site), nil
	}
	r, err := s.probeRequest(workspace, site)
	if err != nil {
		return probe.Result{}, err
	}
	return s.probe.Check(ctx, r), nil
}

// rawCheck runs a TCP, ping or DNS check.
func (s *Service) rawCheck(ctx context.Context, workspace string, site Site) probe.Result {
	if site.Type == typeDNS {
		return s.dns.Check(ctx, dnsProbe(workspace, site))
	}
	target := probe.Target{WorkspaceID: workspace, Host: site.Host, Timeout: time.Duration(site.TimeoutMS) * time.Millisecond}
	if site.Type == typePing {
		return s.ping.Check(ctx, target)
	}
	if site.Port != nil && *site.Port > 0 && *site.Port <= math.MaxUint16 {
		target.Port = uint16(*site.Port)
	}
	return s.tcp.Check(ctx, target)
}

func dnsProbe(workspace string, site Site) probe.DNSTarget {
	return probe.DNSTarget{
		WorkspaceID: workspace, Name: site.Host, Type: site.DNSType, Mode: site.DNSMode, Records: site.DNSRecords,
		Server: serverHost(site.DNSServer), Port: serverPort(site.DNSServer), Public: domain.Public,
		Timeout: time.Duration(site.TimeoutMS) * time.Millisecond,
	}
}

func (s *Service) probeRequest(workspace string, site Site) (probe.Request, error) {
	status, err := probe.ParseStatusSet(site.ExpectedStatus)
	if err != nil {
		return probe.Request{}, err
	}
	headers, err := s.readSiteHeaders(site)
	if err != nil {
		return probe.Request{}, err
	}
	body, err := s.requestBody(site)
	if err != nil {
		return probe.Request{}, err
	}
	return probe.Request{
		WorkspaceID: workspace, URL: site.URL, Method: site.Method, Body: []byte(body), Headers: headers,
		Timeout: time.Duration(site.TimeoutMS) * time.Millisecond, ExpectedStatus: status,
		Keyword: site.Keyword, KeywordMode: site.KeywordMode, FollowRedirects: site.FollowRedirects, InsecureTLS: site.InsecureTLS,
	}, nil
}
