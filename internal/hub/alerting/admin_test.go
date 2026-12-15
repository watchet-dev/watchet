package alerting_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS1_ENG_2_AdminSelfJoinRaisesMandatoryAlert(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := "/api/watchet/w/" + s.W.Slug + "/members/self"
	count := func() int64 {
		t.Helper()
		return h.Read(t, `SELECT count(*) AS n FROM incidents
			WHERE kind = 'workspace_admin_joined' AND point = 1 AND workspace_id = ?`, s.W.ID)[0]["n"].(int64)
	}
	if res := s.Adm.Do("POST", path, map[string]string{"role": "observer"}, apptest.Confirm("member.self", s.W.ID)); res.Status() != 200 {
		t.Fatalf("self add: %d %s", res.Status(), res.Code())
	}
	if n := count(); n != 1 {
		t.Fatalf("admin join alerts = %d, want 1", n)
	}
	if res := s.Adm.Do("POST", path, map[string]string{"role": "developer"}, apptest.Confirm("member.self", s.W.ID)); res.Status() != 200 {
		t.Fatalf("self role change: %d %s", res.Status(), res.Code())
	}
	if n := count(); n != 2 {
		t.Fatalf("admin join alerts after role change = %d, want 2", n)
	}
	if res := s.Adm.Do("POST", path, map[string]string{"role": "developer"}, apptest.Confirm("member.self", s.W.ID)); res.Status() != 200 {
		t.Fatalf("unchanged self role: %d", res.Status())
	}
	if n := count(); n != 2 {
		t.Fatalf("unchanged role raised an alert: %d", n)
	}
	reasons := h.Read(t, `SELECT last_reason, url FROM incidents WHERE kind = 'workspace_admin_joined' ORDER BY created, id`)
	if len(reasons) != 2 || reasons[1]["last_reason"] == reasons[0]["last_reason"] {
		t.Fatalf("reasons = %v", reasons)
	}
	// Members is a tab of the workspace settings page; the SPA has no /members route.
	if want := "/w/" + s.W.Slug + "/settings?tab=members"; reasons[0]["url"] != want {
		t.Fatalf("url = %v, want %s", reasons[0]["url"], want)
	}
}
