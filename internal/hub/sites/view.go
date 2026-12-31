package sites

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

// SiteView includes the site's masked headers and summary. Its body replaces the stored one and is nil for a reader
// without sites.manage (S2-API-20).
type SiteView struct {
	Site
	Body      *string           `json:"body"`
	Headers   map[string]string `json:"headers"`
	Uptime24H *float64          `json:"uptime_24h"`
}

// LinkedSite identifies a site served by the same certificate target.
type LinkedSite struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// TargetView includes the derived certificate state and its linked sites.
type TargetView struct {
	SSLTarget
	Sites    []LinkedSite `json:"sites"`
	Stale    bool         `json:"stale"`
	State    string       `json:"state"`
	DaysLeft *int64       `json:"days_left"`
	// DomainState and DomainDaysLeft describe the domain registration (S12-API-1).
	DomainState    string `json:"domain_state"`
	DomainDaysLeft *int64 `json:"domain_days_left"`
}

// ViewSite projects stored configuration into a masked API response for a caller that manages sites.
func (s *Service) ViewSite(ctx context.Context, q db.Querier, ws string, site Site) (SiteView, error) {
	headers, err := s.MaskedHeaders(site)
	if err != nil {
		return SiteView{}, err
	}
	body, err := s.requestBody(site)
	if err != nil {
		return SiteView{}, err
	}
	totals, err := s.uptime24(ctx, q, ws, []Site{site})
	return SiteView{Site: site, Body: &body, Headers: headers, Uptime24H: totals[site.ID].pct()}, err
}

// ViewTarget computes certificate state at the current time.
func (s *Service) ViewTarget(ctx context.Context, q db.Querier, ws string, target SSLTarget) (TargetView, error) {
	cfg, err := settings.Get(ctx, q)
	if err != nil {
		return TargetView{}, err
	}
	linked, err := targetSites(ctx, q, ws, target.ID)
	if err != nil {
		return TargetView{}, err
	}
	return certificateView(target, linked, s.clock.Now(), warnDays(target, cfg), cfg.DomainWarnD), nil
}

func certificateView(target SSLTarget, linked []LinkedSite, now time.Time, warn, domainWarn int) TargetView {
	stamp := now.UnixMilli()
	view := TargetView{SSLTarget: target, Sites: linked}
	view.Stale = target.LastCheckedMS != nil && (target.LastOKMS == nil || stamp-*target.LastOKMS > (24*time.Hour).Milliseconds())
	if target.NotAfterMS != nil {
		days := certificateDaysLeft(*target.NotAfterMS, stamp)
		view.DaysLeft = &days
	}
	// A check the hub could not make says nothing about the certificate; a failed connection does not make its known
	// dates untrue, so expired and expiring win over it and the error is shown beside them (S2-SSL-6).
	unreachable := target.Error != "" && target.Error != hubOffline && !probe.Unavailable(target.Error)
	switch {
	case target.LastCheckedMS == nil:
		view.State = "pending"
	case target.LastOKMS == nil || target.NotAfterMS == nil:
		view.State = "error"
		if !unreachable {
			view.State = "pending"
		}
	case *target.NotAfterMS <= stamp:
		view.State = "expired"
	case unreachable && *view.DaysLeft <= int64(warn):
		view.State = "expiring"
	case unreachable:
		view.State = "error"
	case target.ChainValid == nil || !*target.ChainValid || target.HostnameOK == nil || !*target.HostnameOK ||
		target.NotBeforeMS != nil && *target.NotBeforeMS > stamp:
		view.State = "invalid"
	case *view.DaysLeft <= int64(warn):
		view.State = "expiring"
	default:
		view.State = "ok"
	}
	view.DomainState, view.DomainDaysLeft = domainView(target, stamp, domainWarn)
	return view
}

func domainView(target SSLTarget, now int64, warn int) (string, *int64) {
	var days *int64
	if target.DomainExpiresMS != nil {
		left := certificateDaysLeft(*target.DomainExpiresMS, now)
		days = &left
	}
	switch {
	case !target.Enabled || !target.DomainOn:
		return "off", days
	case target.DomainCheckedMS == nil:
		return "pending", days
	case target.DomainError == domainNotPublic:
		return "skipped", days
	case target.DomainError == domainNoDate || target.DomainError == domainNoService:
		return "unknown", days
	case days == nil:
		// A failed refresh of a known date keeps the date's state; domain_error still names the failure (S12-LKP-6).
		return "error", days
	case *target.DomainExpiresMS <= now:
		return "expired", days
	case *days <= int64(warn):
		return "expiring", days
	default:
		return "ok", days
	}
}
