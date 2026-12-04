package sites

import (
	"fmt"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

const (
	unknown  = "unknown"
	up       = "up"
	down     = "down"
	degraded = "degraded"
	paused   = "paused"

	siteDown     = "site_down"
	siteDegraded = "site_degraded"
)

func advanceState(state State, site Site, result probe.Result) (State, []alertAction) {
	slow := result.OK && site.LatencyThresholdMS > 0 && result.LatencyMS > int64(site.LatencyThresholdMS)
	switch {
	case !result.OK:
		state.ConsecutiveFails++
		state.ConsecutiveSlow = 0
	case slow:
		state.ConsecutiveFails = 0
		state.ConsecutiveSlow++
	default:
		state.ConsecutiveFails, state.ConsecutiveSlow = 0, 0
	}
	resolveDegraded := alertAction{kind: siteDegraded, severity: alerting.Warning, reason: "latency normal"}
	switch {
	case state.Status == unknown && result.OK:
		state.Status = up
	case (state.Status == unknown || state.Status == up || state.Status == degraded) && state.ConsecutiveFails >= site.FailThreshold:
		state.Status = down
		return state, []alertAction{resolveDegraded, {open: true, kind: siteDown, severity: alerting.Critical, reason: result.Error}}
	case state.Status == up && state.ConsecutiveSlow >= 3:
		state.Status = degraded
		return state, []alertAction{{
			open: true, kind: siteDegraded, severity: alerting.Warning, value: float64(result.LatencyMS),
			reason: fmt.Sprintf("latency %d ms over %d ms", result.LatencyMS, site.LatencyThresholdMS),
		}}
	case state.Status == degraded && result.OK && !slow:
		state.Status = up
		return state, []alertAction{resolveDegraded}
	case state.Status == down && result.OK:
		state.Status = up
		return state, []alertAction{{kind: siteDown, severity: alerting.Critical, reason: "recovered"}}
	}
	return state, nil
}
