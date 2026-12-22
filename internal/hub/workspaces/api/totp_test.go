package api_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS18_WS_1_OwnerSetsTheRequirement(t *testing.T) {
	t.Parallel()
	tm := newTeam(t)
	settings := tm.base + "/settings"
	on := map[string]bool{"totp_required": true}
	want(t, tm.s.Obs.Do("PATCH", settings, map[string]bool{"totp_required": false}), 403, "forbidden")
	want(t, tm.s.Adm.Do("PATCH", settings, on), 403, "not_member")
	want(t, tm.s.Dev.Do("PATCH", settings, map[string]any{}), 400, "validation")
	want(t, tm.s.Dev.Do("PATCH", settings, on), 409, "totp_not_enabled")
	secret, _ := tm.h.EnableTOTP(tm.s.Dev)
	r := tm.s.Dev.Do("PATCH", settings, on)
	want(t, r, 200, "")
	if !r.Contains(`"totp_required":true`) {
		t.Fatal("the setting is not returned")
	}
	want(t, tm.s.Dev.Do("PATCH", settings, on), 200, "")
	rows := tm.h.Read(t, "SELECT meta, workspace_id FROM audit_log WHERE action = 'workspace.totp_required'")
	if len(rows) != 1 || rows[0]["meta"] != `{"required":true}` || rows[0]["workspace_id"] != tm.s.W.ID {
		t.Fatalf("audit: %v", rows)
	}
	// Turning it off weakens the workspace, so it takes the password and the code.
	off := map[string]bool{"totp_required": false}
	want(t, tm.s.Dev.Do("PATCH", settings, off), 403, "confirm_required")
	if !tm.s.Dev.Do("GET", root+"/me", nil).Contains(`"totp_required":true`) {
		t.Fatal("the requirement was turned off without a confirmation")
	}
	want(t, tm.s.Dev.Do("PATCH", settings, off, apptest.ConfirmTOTP("workspace.totp_off", tm.s.W.ID, secret)), 200, "")
	want(t, tm.s.Dev.Do("PATCH", settings, off), 200, "")
	if len(tm.h.Read(t, "SELECT id FROM audit_log WHERE action = 'workspace.totp_required'")) != 2 {
		t.Fatal("turning the requirement off was not audited")
	}
}

func TestS18_WS_2_S18_WS_3_RequirementRefusesCallersWithoutTOTP(t *testing.T) {
	t.Parallel()
	tm := newTeam(t)
	tm.h.EnableTOTP(tm.s.Dev)
	want(t, tm.s.Dev.Do("PATCH", tm.base+"/settings", map[string]bool{"totp_required": true}), 200, "")
	other := root + "/w/" + tm.s.W2.Slug
	// A member without TOTP: refused on reads and writes of this workspace only.
	want(t, tm.s.Obs.Do("GET", tm.base+"/members", nil), 403, "totp_required")
	want(t, tm.s.Obs.Do("GET", tm.base+"/incidents", nil), 403, "totp_required")
	want(t, tm.s.Obs.Do("POST", tm.base+"/incidents/none/ack", nil), 403, "totp_required")
	r := tm.s.Obs.Do("GET", root+"/me", nil)
	want(t, r, 200, "")
	if !r.Contains(`"totp_required":true`) {
		t.Fatal("me does not report the requirement")
	}
	want(t, tm.s.Other.Do("GET", other+"/members", nil), 200, "")
	if !tm.s.Other.Do("GET", root+"/me", nil).Contains(`"totp_required":false`) {
		t.Fatal("the other workspace reports a requirement")
	}
	// A caller who is not a member still gets 404, without learning about the requirement.
	want(t, tm.s.Other.Do("GET", tm.base+"/members", nil), 404, "not_found")
	// A hub admin without TOTP is refused inside the workspace, not on the hub's own routes for it.
	want(t, tm.s.Adm.Do("GET", tm.base+"/members", nil), 403, "totp_required")
	want(t, tm.s.Adm.Do("POST", tm.base+"/members/self", map[string]string{"role": "developer"}, apptest.Confirm("member.self", tm.s.W.ID)), 403, "totp_required")
	want(t, tm.s.Adm.Do("PATCH", root+"/workspaces/"+tm.s.W.ID, map[string]string{"name": "Renamed"}), 200, "")
	want(t, tm.s.Adm.Do("GET", root+"/workspaces/"+tm.s.W.ID+"/limits", nil), 200, "")
	// Members with TOTP get through.
	want(t, tm.s.Dev.Do("GET", tm.base+"/members", nil), 200, "")
	tm.h.EnableTOTP(tm.s.Obs)
	want(t, tm.s.Obs.Do("GET", tm.base+"/members", nil), 200, "")
	tm.h.EnableTOTP(tm.s.Adm)
	want(t, tm.s.Adm.Do("GET", tm.base+"/members", nil), 200, "")
}

func TestS18_WS_4_MembersListShowsTOTPToManagers(t *testing.T) {
	t.Parallel()
	tm := newTeam(t)
	tm.h.EnableTOTP(tm.s.Obs)
	type member struct {
		User struct{ Email string }
		TOTP *bool `json:"totp"`
	}
	list := func(c *apptest.Client, base string) []member {
		t.Helper()
		var page struct{ Items []member }
		r := c.Do("GET", base+"/members", nil)
		want(t, r, 200, "")
		r.Decode(&page)
		return page.Items
	}
	for name, c := range map[string]*apptest.Client{"owner": tm.s.Dev, "admin": tm.s.Adm} {
		for _, m := range list(c, tm.base) {
			if m.TOTP == nil || *m.TOTP != (m.User.Email == "obs@test.local") {
				t.Fatalf("%s sees %s: %v", name, m.User.Email, m.TOTP)
			}
		}
	}
	for _, m := range list(tm.s.Obs, tm.base) {
		if m.TOTP != nil {
			t.Fatalf("an observer sees the TOTP state of %s", m.User.Email)
		}
	}
	// A developer holding members.manage sees it.
	for _, m := range list(tm.s.Other, root+"/w/"+tm.s.W2.Slug) {
		if m.TOTP == nil {
			t.Fatal("a member manager does not see the TOTP state")
		}
	}
}
