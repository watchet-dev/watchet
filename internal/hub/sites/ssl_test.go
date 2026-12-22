package sites

import (
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

func TestS2_SSL_1_S2_SSL_2_CertificateLevels(t *testing.T) {
	t.Parallel()
	now := time.Unix(1767225600, 0)
	for _, tc := range []struct {
		name        string
		days        int
		invalid     bool
		notYet      bool
		wrongHost   bool
		wantInvalid string
		severity    alerting.Severity
	}{
		{"valid", 40, false, false, false, "", ""},
		{"warning inclusive", 14, false, false, false, "", alerting.Warning},
		{"critical inclusive", 3, false, false, false, "", alerting.Critical},
		{"expired", -1, true, false, false, "expired", ""},
		{"not yet valid", 13, true, true, false, "not yet valid", ""},
		{"wrong host", 13, false, false, true, "hostname mismatch", ""},
		{"untrusted", 13, true, false, false, "untrusted chain", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := probe.TLSResult{
				CheckedMS: now.UnixMilli(), Connected: true, Serial: "42",
				NotBefore: now.AddDate(0, 0, -4), NotAfter: now.AddDate(0, 0, tc.days),
				ChainValid: !tc.invalid, HostnameOK: !tc.wrongHost,
			}
			if tc.notYet {
				result.NotBefore = now.AddDate(0, 0, 1)
			}
			target, actions := evaluateTLS(SSLTarget{}, result, now, 14, 3, false, false)
			if target.Serial != "42" || target.LastOKMS == nil || *target.LastOKMS != result.CheckedMS {
				t.Fatalf("TLS result was not captured: %+v", target)
			}
			var gotInvalid string
			var severity alerting.Severity
			var invalidResolved, expiryResolved bool
			for _, action := range actions {
				switch action.kind {
				case "ssl_invalid":
					if action.open {
						gotInvalid = action.reason
					} else {
						invalidResolved = true
					}
				case "ssl_expiry":
					if action.open {
						severity = action.severity
					} else {
						expiryResolved = true
					}
				}
			}
			if gotInvalid != tc.wantInvalid || invalidResolved != (tc.wantInvalid == "") ||
				severity != tc.severity || expiryResolved != (tc.wantInvalid == "" && tc.severity == "") {
				t.Fatalf("actions = %+v", actions)
			}
		})
	}
}

func TestS2_SSL_0_Renewal(t *testing.T) {
	t.Parallel()
	now := time.Unix(1767225600, 0)
	res := probe.TLSResult{Connected: true, Serial: "2", NotBefore: now.AddDate(0, 0, -1), NotAfter: now.AddDate(0, 0, 9), ChainValid: true, HostnameOK: true}
	_, actions := evaluateTLS(SSLTarget{Serial: "1"}, res, now, 14, 3, false, false)
	if len(actions) < 3 || actions[0].kind != "ssl_expiry" || actions[0].open ||
		actions[1].kind != "ssl_invalid" || actions[1].open ||
		actions[0].reason != "certificate replaced" || actions[1].reason != "certificate replaced" {
		t.Fatalf("old certificate was not resolved first: %+v", actions)
	}
}

func TestS2_SSL_3_ConnectFailures(t *testing.T) {
	t.Parallel()
	now := time.Unix(1767225600, 0)
	for _, linked := range []bool{true, false} {
		target := SSLTarget{Serial: "known"}
		res := probe.TLSResult{CheckedMS: now.UnixMilli(), Error: "connect: refused"}
		var actions []alertAction
		target, actions = evaluateTLS(target, res, now, 14, 3, linked, true)
		if target.ConsecutiveConnFails != 0 || target.Error != "hub offline" || len(actions) != 0 {
			t.Fatalf("offline check advanced: %+v %+v", target, actions)
		}
		target, actions = evaluateTLS(target, res, now, 14, 3, linked, false)
		if target.Serial != "known" || target.ConsecutiveConnFails != 1 || len(actions) != 0 {
			t.Fatalf("first connect failure: %+v %+v", target, actions)
		}
		target, actions = evaluateTLS(target, res, now, 14, 3, linked, false)
		if target.ConsecutiveConnFails != 2 || linked && len(actions) != 0 ||
			!linked && (len(actions) != 1 || actions[0].kind != "ssl_unreachable" || !actions[0].open) {
			t.Fatalf("second connect failure: %+v %+v", target, actions)
		}
	}
	// A check the hub could not make says so and changes nothing else (S2-RUN-7).
	unknown := SSLTarget{Serial: "known", ConsecutiveConnFails: 1}
	unknown, actions := evaluateTLS(unknown, probe.TLSResult{CheckedMS: now.UnixMilli(), Error: probe.AddressesUnknown}, now, 14, 3, false, false)
	if unknown.ConsecutiveConnFails != 1 || unknown.Error != probe.AddressesUnknown || unknown.Serial != "known" || len(actions) != 0 {
		t.Fatalf("check without hub addresses advanced: %+v %+v", unknown, actions)
	}
	// A target that failed while linked still alerts once its last site unlinks.
	target := SSLTarget{ConsecutiveConnFails: 5}
	res := probe.TLSResult{CheckedMS: now.UnixMilli(), Error: "connect: refused"}
	_, actions = evaluateTLS(target, res, now, 14, 3, false, false)
	if len(actions) != 1 || actions[0].kind != "ssl_unreachable" || !actions[0].open {
		t.Fatalf("unlinked failing target did not alert: %+v", actions)
	}
}

func TestS2_SSL_5_CertificateEventAddress(t *testing.T) {
	t.Parallel()
	target := SSLTarget{ID: "target", Host: "2001:db8::1", Port: 4443}
	action := alertAction{open: true, kind: "ssl_expiry", severity: alerting.Warning, reason: "expires in 13 days (2026-01-14)", value: 13}
	got := sslEvent("ws-id", "ws-slug", target, action)
	if got.WorkspaceID != "ws-id" || got.SourceType != "ssl" || got.SourceID != "target" ||
		got.SourceName != "[2001:db8::1]:4443" || got.URL != "/w/ws-slug/ssl" ||
		got.Kind != action.kind || got.Severity != action.severity || got.Reason != action.reason || got.Value != action.value {
		t.Fatalf("incorrect certificate event: %+v", got)
	}
}
