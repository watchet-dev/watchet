package api_test

import (
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/sites/domain"
)

type domainTarget struct {
	ID          string `json:"id"`
	CheckDomain bool   `json:"check_domain"`
	DomainOn    bool   `json:"domain_on"`
	Domain      string `json:"domain"`
	DomainError string `json:"domain_error"`
	DomainState string `json:"domain_state"`
	DaysLeft    *int64 `json:"domain_days_left"`
}

// TestS12_API_1_S12_CFG_1_S12_CFG_3_DomainCheckSwitches drives the switches over HTTP. The automatic target is
// renamed to a public host in the database, so the domain job has something to ask and no check leaves the test.
func TestS12_API_1_S12_CFG_1_S12_CFG_3_DomainCheckSwitches(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	const path = "/api/watchet/w/ws/"
	getTarget := func(id string) domainTarget {
		t.Helper()
		var target domainTarget
		r := client.Do("GET", path+"ssl/"+id, nil)
		expect(t, r, 200, "")
		r.Decode(&target)
		return target
	}
	incidents := func(id string) []map[string]any {
		t.Helper()
		return h.Read(t, "SELECT severity,state FROM incidents WHERE kind='domain_expiry' AND source_id=? ORDER BY started_ms,id", id)
	}

	r := client.Do("POST", path+"sites", map[string]string{"url": "https://localhost/"})
	expect(t, r, 201, "")
	var site struct {
		ID          string  `json:"id"`
		CheckDomain bool    `json:"check_domain"`
		SSLTargetID *string `json:"ssl_target_id"`
	}
	r.Decode(&site)
	if !site.CheckDomain || site.SSLTargetID == nil {
		t.Fatalf("new site: %+v", site)
	}
	auto := *site.SSLTargetID
	if target := getTarget(auto); target.CheckDomain || !target.DomainOn || target.DomainState != "pending" {
		t.Fatalf("automatic target: %+v", target)
	}
	if err := h.RunJob("domain_expiry"); err != nil {
		t.Fatal(err)
	}
	if target := getTarget(auto); target.DomainState != "skipped" || target.DomainError != "not_public" {
		t.Fatalf("localhost was not skipped: %+v", target)
	}
	r = client.Do("PATCH", path+"ssl/"+auto, map[string]bool{"check_domain": false})
	expect(t, r, 400, "validation")
	if !strings.Contains(string(r.Body()), `"check_domain"`) || !strings.Contains(string(r.Body()), "not_allowed") {
		t.Fatalf("automatic target switch: %s", r.Body())
	}

	h.Exec(t, "UPDATE ssl_targets SET host='www.example.com' WHERE id=?", auto)
	h.Registry().Set("example.com", domain.Result{State: domain.Registered, Source: "rdap", Expires: h.Clock().Now().AddDate(0, 0, 10)})
	if err := h.RunJob("domain_expiry"); err != nil {
		t.Fatal(err)
	}
	target := getTarget(auto)
	if target.Domain != "example.com" || target.DomainState != "expiring" || target.DaysLeft == nil || *target.DaysLeft != 10 {
		t.Fatalf("after the lookup: %+v", target)
	}
	if got := incidents(auto); len(got) != 1 || got[0]["severity"] != "warning" || got[0]["state"] != "open" {
		t.Fatalf("incidents: %v", got)
	}

	expect(t, client.Do("PATCH", path+"sites/"+site.ID, map[string]bool{"check_domain": false}), 200, "")
	if target := getTarget(auto); target.DomainOn || target.DomainState != "off" {
		t.Fatalf("switched off: %+v", target)
	}
	if got := incidents(auto); len(got) != 1 || got[0]["state"] != "resolved" {
		t.Fatalf("switching off kept the incident: %v", got)
	}
	expect(t, client.Do("PATCH", path+"sites/"+site.ID, map[string]bool{"check_domain": true}), 200, "")
	if err := h.RunJob("domain_expiry"); err != nil {
		t.Fatal(err)
	}
	if got := incidents(auto); len(got) != 2 || got[1]["state"] != "open" {
		t.Fatalf("switching on did not evaluate again: %v", got)
	}
	if n := h.Registry().Asked("example.com"); n != 1 {
		t.Fatalf("example.com asked %d times; the cached answer serves the target again", n)
	}

	r = client.Do("POST", path+"ssl", map[string]any{"host": "localhost", "port": 8443})
	expect(t, r, 201, "")
	var own domainTarget
	r.Decode(&own)
	if !own.CheckDomain || !own.DomainOn {
		t.Fatalf("standalone target: %+v", own)
	}
	expect(t, client.Do("PATCH", path+"ssl/"+own.ID, map[string]bool{"check_domain": false}), 200, "")
	if target := getTarget(own.ID); target.CheckDomain || target.DomainOn || target.DomainState != "off" {
		t.Fatalf("standalone target switched off: %+v", target)
	}
	r = client.Do("POST", path+"ssl", map[string]any{"host": "localhost", "port": 8444, "check_domain": false})
	expect(t, r, 201, "")
	r.Decode(&own)
	if own.CheckDomain {
		t.Fatalf("created with the check off: %+v", own)
	}
}
