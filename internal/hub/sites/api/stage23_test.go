package api_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// The warning days of a certificate live in its override of the ssl_expiry rule, so the certificate and the rules show
// one number whichever side changes it.
func TestS23_WRN_1_S23_WRN_2_S23_WRN_3_S23_WRN_4_WarnDaysOfACertificate(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	const ws = "/api/watchet/w/ws/"
	type certificate struct {
		ID       string `json:"id"`
		WarnDays *int   `json:"warn_days"`
		State    string `json:"state"`
	}
	var made certificate
	r := client.Do("POST", ws+"ssl", map[string]any{"host": "mail.example.com", "port": 993, "warn_days": 30})
	expect(t, r, 201, "")
	r.Decode(&made)
	if made.WarnDays == nil || *made.WarnDays != 30 {
		t.Fatalf("created = %+v", made)
	}
	expires := h.Clock().Now().AddDate(0, 0, 20).UnixMilli()
	h.Exec(t, "UPDATE ssl_targets SET last_checked_ms=1,last_ok_ms=1,not_after_ms=?,chain_valid=1,hostname_ok=1 WHERE id=?", expires, made.ID)
	state := func(step, want string, days int) {
		t.Helper()
		var one certificate
		r := client.Do("GET", ws+"ssl/"+made.ID, nil)
		expect(t, r, 200, "")
		r.Decode(&one)
		var list struct{ Items []certificate }
		r = client.Do("GET", ws+"ssl?state="+want, nil)
		expect(t, r, 200, "")
		r.Decode(&list)
		if one.State != want || len(list.Items) != 1 || (one.WarnDays == nil) != (days == 0) || days != 0 && *one.WarnDays != days {
			t.Fatalf("%s: %+v, %d in the list", step, one, len(list.Items))
		}
	}
	state("30 days of its own", "expiring", 30)
	rules := func() []map[string]any {
		return h.Read(t, "SELECT id,threshold FROM alert_rules WHERE target_id=?", made.ID)
	}
	if got := rules(); len(got) != 1 {
		t.Fatalf("overrides = %v", got)
	}
	expect(t, client.Do("PATCH", ws+"alert-rules/"+rules()[0]["id"].(string), map[string]any{"threshold": 10}), 200, "")
	state("changed in the rules", "ok", 10)
	expect(t, client.Do("PATCH", ws+"ssl/"+made.ID, map[string]any{"warn_days": 21}), 200, "")
	state("changed in the certificate", "expiring", 21)
	expect(t, client.Do("PATCH", ws+"ssl/"+made.ID, map[string]any{"warn_days": 2}), 400, "validation")
	expect(t, client.Do("PATCH", ws+"ssl/"+made.ID, map[string]any{"warn_days": nil}), 200, "")
	state("the common threshold again", "ok", 0)
	if got := rules(); len(got) != 0 {
		t.Fatalf("overrides = %v", got)
	}
	audit := h.Read(t, "SELECT meta FROM audit_log WHERE action='ssl.update'")
	if len(audit) != 2 || audit[0]["meta"] != `{"fields":["warn_days"]}` {
		t.Fatalf("audit = %v", audit)
	}
	expect(t, client.Do("PATCH", ws+"ssl/"+made.ID, map[string]any{"warn_days": 40}), 200, "")
	expect(t, client.Do("DELETE", ws+"ssl/"+made.ID, nil), 204, "")
	if got := rules(); len(got) != 0 {
		t.Fatalf("the override outlived its certificate: %v", got)
	}
}
