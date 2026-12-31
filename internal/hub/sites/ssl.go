package sites

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

type alertAction struct {
	open     bool
	kind     string
	severity alerting.Severity
	reason   string
	value    float64
}

const (
	sslExpiry      = "ssl_expiry"
	sslInvalid     = "ssl_invalid"
	sslUnreachable = "ssl_unreachable"
	// thresholdCleared resolves an expiry alert of a certificate or domain that was not renewed: the threshold changed.
	thresholdCleared = "expiry threshold cleared"
	hubOffline       = "hub offline"
	maxWarnDays      = 365
)

// warnDays is the number of days before expiry from which a target warns: its own or the common one, never fewer than
// the critical threshold, which stays common (S23-WRN-3).
func warnDays(target SSLTarget, cfg settings.Settings) int {
	if target.WarnDays == nil {
		return cfg.SSLWarnD
	}
	return max(*target.WarnDays, cfg.SSLCritD)
}

func evaluateTLS(target SSLTarget, result probe.TLSResult, now time.Time, warn, crit int, linked, offline bool) (SSLTarget, []alertAction) {
	target.LastCheckedMS = &result.CheckedMS
	if !result.Connected {
		return failedTLS(target, result.Error, linked, offline)
	}

	var actions []alertAction
	verified := "certificate verified"
	if target.Serial != "" && target.Serial != result.Serial {
		verified = "certificate replaced"
		actions = append(actions, sslResolve(sslExpiry, verified))
	}
	target.LastOKMS = &result.CheckedMS
	target.ConsecutiveConnFails, target.Error = 0, ""
	target.Issuer, target.Subject, target.Serial = result.Issuer, result.Subject, result.Serial
	target.SANs = slices.Clone(result.SANs)
	before, after := result.NotBefore.UnixMilli(), result.NotAfter.UnixMilli()
	target.NotBeforeMS, target.NotAfterMS = &before, &after
	target.ChainValid, target.HostnameOK = &result.ChainValid, &result.HostnameOK
	actions = append(actions, sslResolve(sslUnreachable, "connected"))

	if reason := invalidCertificate(now, result); reason != "" {
		actions = append(actions, alertAction{open: true, kind: sslInvalid, severity: alerting.Critical, reason: reason})
		return target, actions
	}
	actions = append(actions, sslResolve(sslInvalid, verified))
	days := certificateDaysLeft(after, now.UnixMilli())
	if days > int64(warn) {
		return target, append(actions, sslResolve(sslExpiry, thresholdCleared))
	}
	severity := alerting.Warning
	if days <= int64(crit) {
		severity = alerting.Critical
	}
	return target, append(actions, alertAction{
		open: true, kind: sslExpiry, severity: severity, value: float64(days),
		reason: fmt.Sprintf("expires in %d days (%s)", days, result.NotAfter.UTC().Format(time.DateOnly)),
	})
}

func failedTLS(target SSLTarget, reason string, linked, offline bool) (SSLTarget, []alertAction) {
	if offline {
		target.Error = hubOffline
		return target, nil
	}
	target.Error = reason
	if probe.Unavailable(reason) {
		return target, nil
	}
	target.ConsecutiveConnFails++
	if linked || target.ConsecutiveConnFails < 2 {
		return target, nil
	}
	return target, []alertAction{{open: true, kind: sslUnreachable, severity: alerting.Warning, reason: reason}}
}

func invalidCertificate(now time.Time, result probe.TLSResult) string {
	switch {
	case !now.Before(result.NotAfter):
		return "expired"
	case now.Before(result.NotBefore):
		return "not yet valid"
	case !result.ChainValid:
		return "untrusted chain"
	case !result.HostnameOK:
		return "hostname mismatch"
	default:
		return ""
	}
}

func certificateDaysLeft(expiresMS, nowMS int64) int64 {
	const dayMS = int64(24 * time.Hour / time.Millisecond)
	delta := expiresMS - nowMS
	days := delta / dayMS
	if delta < 0 && delta%dayMS != 0 {
		days--
	}
	return days
}

func sslResolve(kind, reason string) alertAction {
	severity := alerting.Warning
	if kind == sslInvalid {
		severity = alerting.Critical
	}
	return alertAction{kind: kind, severity: severity, reason: reason}
}

func sslEvent(workspaceID, slug string, target SSLTarget, action alertAction) alerting.Event {
	return alerting.Event{
		WorkspaceID: workspaceID, SourceType: "ssl", SourceID: target.ID,
		SourceName: net.JoinHostPort(target.Host, strconv.Itoa(target.Port)),
		URL:        "/w/" + slug + "/ssl",
		Kind:       action.kind, Severity: action.severity, Reason: action.reason, Value: action.value,
	}
}
