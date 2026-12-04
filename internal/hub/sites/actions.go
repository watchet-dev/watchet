package sites

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

// CheckNow asks the scheduler for the committed result of the site's next or current run.
func (s *Service) CheckNow(ctx context.Context, ws, id string) (CheckResult, error) {
	site, err := readSite(ctx, s.db.Reader(), ws, id)
	if err != nil {
		return CheckResult{}, err
	}
	if site.Paused {
		return CheckResult{}, pausedError()
	}
	ctx, cancel := clock.WithTimeout(ctx, s.clock, time.Duration(site.TimeoutMS)*time.Millisecond+5*time.Second)
	defer cancel()
	outcome, err := s.scheduler.RunNow(ctx, schedule.Key("site:"+id))
	if err != nil {
		return CheckResult{}, fmt.Errorf("wait for check outcome: %w", err)
	}
	result, ok := outcome.Value.(resultOutcome)
	if !ok {
		return CheckResult{}, errors.New("unexpected check outcome")
	}
	if result.status == paused {
		return CheckResult{}, pausedError()
	}
	if result.disposition == resultDropped {
		return CheckResult{}, db.ErrNotFound
	}
	return checkResult(result.check), nil
}

func pausedError() error {
	return &httpx.Error{Status: http.StatusConflict, Code: "site_paused", Message: "site is paused"}
}

// CheckTarget verifies that a check can be requested for this workspace's enabled target.
func (s *Service) CheckTarget(ctx context.Context, ws, id string) error {
	target, err := readTarget(ctx, s.db.Reader(), ws, id)
	if err != nil {
		return err
	}
	if !target.Enabled {
		return &httpx.Error{Status: http.StatusConflict, Code: "ssl_disabled", Message: "SSL target is disabled"}
	}
	return &httpx.Error{Status: http.StatusServiceUnavailable, Code: "busy", Message: "SSL check unavailable"}
}

// TestDraft shares the worker pool with scheduled checks and discards its observation.
func (s *Service) TestDraft(ctx context.Context, ws string, input Fields) (CheckResult, error) {
	q := s.db.Reader()
	var previous Site
	if headerSite, ok := input["site_id"]; ok {
		delete(input, "site_id")
		var id string
		if err := json.Unmarshal(headerSite, &id); err != nil || id == "" {
			return CheckResult{}, &httpx.Error{Status: 400, Code: "bad_request", Message: "invalid site_id"}
		}
		var err error
		previous, err = readSite(ctx, q, ws, id)
		if err != nil {
			return CheckResult{}, err
		}
	}
	private, err := quota.AllowPrivateTargets(ctx, q, ws)
	if err != nil {
		return CheckResult{}, err
	}
	headers, err := s.readSiteHeaders(previous)
	if err != nil {
		return CheckResult{}, err
	}
	site, merged, _, err := validateSite(input, Site{}, headers, true, s.clock.Now(), s.egress.Allows, egress.Policy{AllowPrivate: private})
	if err != nil {
		return CheckResult{}, err
	}
	request, err := s.probeRequest(ws, site)
	if err != nil {
		return CheckResult{}, err
	}
	request.Headers = merged
	var result probe.Result
	if err := s.scheduler.Do(ctx, func(ctx context.Context) { result = s.probe.Check(ctx, request) }); err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return CheckResult{}, db.ErrBusy
		}
		return CheckResult{}, err
	}
	return checkResult(Check{
		TSMS: result.StartMS, OK: result.OK, StatusCode: result.StatusCode,
		LatencyMS: result.LatencyMS, Error: result.Error,
	}), nil
}
