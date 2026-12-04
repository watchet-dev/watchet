package sites

import (
	"context"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

// SiteView includes the site's masked headers and summary.
type SiteView struct {
	Site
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
}

// ViewSite projects stored configuration into a masked API response.
func (s *Service) ViewSite(ctx context.Context, q db.Querier, ws string, site Site) (SiteView, error) {
	headers, err := s.MaskedHeaders(site)
	if err != nil {
		return SiteView{}, err
	}
	percentages, err := s.uptime24(ctx, q, ws, []Site{site})
	if _, inWrite := q.(*db.Tx); inWrite && errors.Is(err, errRollupLag) {
		err = nil
	}
	return SiteView{Site: site, Headers: headers, Uptime24H: percentages[site.ID]}, err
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
	return certificateView(target, linked, s.clock.Now(), cfg.SSLWarnD), nil
}

func certificateView(target SSLTarget, linked []LinkedSite, now time.Time, warn int) TargetView {
	stamp := now.UnixMilli()
	view := TargetView{SSLTarget: target, Sites: linked}
	view.Stale = target.LastCheckedMS != nil && (target.LastOKMS == nil || stamp-*target.LastOKMS > (24*time.Hour).Milliseconds())
	if target.NotAfterMS != nil {
		days := certificateDaysLeft(*target.NotAfterMS, stamp)
		view.DaysLeft = &days
	}
	switch {
	case target.LastCheckedMS == nil:
		view.State = "pending"
	case target.Error != "" || target.LastOKMS == nil || target.NotAfterMS == nil:
		view.State = "error"
	case *target.NotAfterMS <= stamp:
		view.State = "expired"
	case target.ChainValid == nil || !*target.ChainValid || target.HostnameOK == nil || !*target.HostnameOK ||
		target.NotBeforeMS != nil && *target.NotBeforeMS > stamp:
		view.State = "invalid"
	case *view.DaysLeft <= int64(warn):
		view.State = "expiring"
	default:
		view.State = "ok"
	}
	return view
}
