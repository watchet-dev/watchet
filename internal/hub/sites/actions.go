package sites

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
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
	result, err := s.awaitCheck(ctx, ws, schedule.Key("site:"+id))
	if err != nil {
		return CheckResult{}, err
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

// CheckTarget returns the committed observation for an enabled certificate target.
func (s *Service) CheckTarget(ctx context.Context, ws, id string) (TargetView, error) {
	target, err := readTarget(ctx, s.db.Reader(), ws, id)
	if err != nil {
		return TargetView{}, err
	}
	if !target.Enabled {
		return TargetView{}, sslDisabled()
	}
	wait, cancel := clock.WithTimeout(ctx, s.clock, 15*time.Second)
	defer cancel()
	result, err := s.awaitCheck(wait, ws, schedule.Key("ssl:"+id))
	if err != nil {
		return TargetView{}, err
	}
	if result.disposition == resultDropped {
		current, err := readTarget(ctx, s.db.Reader(), ws, id)
		if err != nil {
			return TargetView{}, err
		}
		if !current.Enabled {
			return TargetView{}, sslDisabled()
		}
		return TargetView{}, db.ErrBusy
	}
	return s.ViewTarget(ctx, s.db.Reader(), ws, result.target)
}

func sslDisabled() error {
	return &httpx.Error{Status: http.StatusConflict, Code: "ssl_disabled", Message: "SSL target is disabled"}
}

func (s *Service) awaitCheck(ctx context.Context, ws string, key schedule.Key) (resultOutcome, error) {
	for {
		outcome, err := s.scheduler.RunNow(ctx, ws, key)
		switch {
		case errors.Is(err, schedule.ErrRemoved):
			continue
		case errors.Is(err, context.DeadlineExceeded):
			return resultOutcome{}, &httpx.Error{Status: http.StatusGatewayTimeout, Code: "check_timeout", Message: "check did not finish in time"}
		case err != nil:
			return resultOutcome{}, err
		}
		result, ok := outcome.Value.(resultOutcome)
		if !ok {
			return resultOutcome{}, errors.New("unexpected check outcome")
		}
		return result, nil
	}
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
	site, merged, _, err := validateSite(input, Site{}, previous.URL, headers, true, siteRules{
		now: s.clock.Now(), allow: s.egress.Allows, policy: egress.Policy{AllowPrivate: private},
		lookup: s.LookupHost(ctx, input), ping: s.pingAvailable,
	})
	if err != nil {
		return CheckResult{}, err
	}
	check := func(ctx context.Context) probe.Result { return s.rawCheck(ctx, ws, site) }
	if site.Type == typeHTTP {
		request, err := s.probeRequest(ws, site)
		if err != nil {
			return CheckResult{}, err
		}
		request.Headers = merged
		check = func(ctx context.Context) probe.Result { return s.probe.Check(ctx, request) }
	}
	var result probe.Result
	if err := s.scheduler.Do(ctx, ws, func(ctx context.Context) { result = check(ctx) }); err != nil {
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

// DNSRecords asks for the present records of a name, for the form of a DNS check (S22-API-2). It changes nothing.
func (s *Service) DNSRecords(ctx context.Context, ws string, input Fields) (probe.DNSRecords, error) {
	for name := range input {
		if name != "host" && name != "dns_type" && name != "dns_server" {
			return probe.DNSRecords{}, &httpx.Error{Status: 400, Code: "bad_request", Message: "unknown request field"}
		}
	}
	draft := maps.Clone(input)
	if draft == nil {
		draft = Fields{}
	}
	draft["type"], draft["dns_mode"] = json.RawMessage(`"dns"`), json.RawMessage(`"absent"`)
	private, err := quota.AllowPrivateTargets(ctx, s.db.Reader(), ws)
	if err != nil {
		return probe.DNSRecords{}, err
	}
	site, _, _, err := validateSite(draft, Site{}, "", nil, true, siteRules{
		now: s.clock.Now(), allow: s.egress.Allows, policy: egress.Policy{AllowPrivate: private}, lookup: s.LookupHost(ctx, draft),
	})
	if err != nil {
		return probe.DNSRecords{}, err
	}
	var found probe.DNSRecords
	err = s.scheduler.Do(ctx, ws, func(ctx context.Context) {
		found = s.dns.Records(ctx, dnsProbe(ws, site), func(record string) bool {
			same, ok := probe.ParseRecord(site.DNSType, record, recordHost)
			return ok && same == record
		})
	})
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		err = db.ErrBusy
	}
	return found, err
}
