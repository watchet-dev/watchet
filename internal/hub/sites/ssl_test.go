package sites

import (
	"slices"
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
	closed := func(kind, reason string) bool {
		return slices.ContainsFunc(actions, func(a alertAction) bool { return !a.open && a.kind == kind && a.reason == reason })
	}
	if actions[0].kind != "ssl_expiry" || !closed("ssl_expiry", "certificate replaced") || !closed("ssl_invalid", "certificate replaced") {
		t.Fatalf("old certificate was not resolved first: %+v", actions)
	}
	// One invalid certificate after another is no recovery in between.
	res.ChainValid = false
	_, actions = evaluateTLS(SSLTarget{Serial: "1"}, res, now, 14, 3, false, false)
	for _, action := range actions {
		if action.kind == "ssl_invalid" && !action.open {
			t.Fatalf("an invalid certificate reads as valid again: %+v", actions)
		}
	}
}

func TestS2_SSL_7_LowerThresholdIsNoRenewal(t *testing.T) {
	t.Parallel()
	now := time.Unix(1767225600, 0)
	res := probe.TLSResult{Connected: true, Serial: "1", NotBefore: now.AddDate(0, 0, -1), NotAfter: now.AddDate(0, 0, 20), ChainValid: true, HostnameOK: true}
	_, actions := evaluateTLS(SSLTarget{Serial: "1"}, res, now, 14, 3, false, false)
	last := actions[len(actions)-1]
	if last.kind != "ssl_expiry" || last.open || last.reason != thresholdCleared {
		t.Fatalf("actions = %+v", actions)
	}
}

func TestS2_SSL_6_StateRestsOnTheKnownCertificate(t *testing.T) {
	t.Parallel()
	now := time.Unix(1767225600, 0)
	stamp, valid := now.UnixMilli(), true
	in := func(days int) *int64 { ms := now.AddDate(0, 0, days).UnixMilli(); return &ms }
	for _, tc := range []struct {
		name, failure string
		expires       *int64
		want          string
	}{
		{"valid, the hub was offline", hubOffline, in(60), "ok"},
		{"valid, the hub did not know its addresses", probe.AddressesUnknown, in(60), "ok"},
		{"nothing known, the hub was offline", hubOffline, nil, "pending"},
		{"nothing known, refused", "connect: refused", nil, "error"},
		{"valid, refused", "connect: refused", in(60), "error"},
		{"soon to expire, refused", "connect: refused", in(5), "expiring"},
		{"expired, refused", "connect: refused", in(-1), "expired"},
		{"expired, the hub was offline", hubOffline, in(-1), "expired"},
	} {
		target := SSLTarget{LastCheckedMS: &stamp, Error: tc.failure, NotAfterMS: tc.expires}
		if tc.expires != nil {
			target.LastOKMS, target.ChainValid, target.HostnameOK = &stamp, &valid, &valid
		}
		if got := certificateView(target, nil, now, 14, 30); got.State != tc.want || got.Error != tc.failure {
			t.Errorf("%s: state %q, error %q; want %q", tc.name, got.State, got.Error, tc.want)
		}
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
