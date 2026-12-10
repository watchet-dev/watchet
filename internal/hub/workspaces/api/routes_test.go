package api_test

import (
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

const root = "/api/watchet"

func want(t *testing.T, r *apptest.Response, status int, code string) {
	t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		t.Fatalf("got %d %s, want %d %s", r.Status(), r.Code(), status, code)
	}
}

func TestS0_WS_1_S0_WS_2(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	for _, slug := range []string{"hello-world", "hello-world-2"} {
		r := s.Adm.Do("POST", root+"/workspaces", map[string]string{"name": " Héllo, World ", "slug": slug})
		want(t, r, 201, "")
	}
	want(t, s.Adm.Do("POST", root+"/workspaces", map[string]string{"name": "Other", "slug": "hello-world"}), 409, "slug_taken")
	for _, expected := range []string{"mixed-name", "mixed-name-2"} {
		r := s.Adm.Do("POST", root+"/workspaces", map[string]string{"name": "Mixed NAME"})
		want(t, r, 201, "")
		var item struct{ Slug string }
		r.Decode(&item)
		if item.Slug != expected {
			t.Fatalf("slug = %q, want %q", item.Slug, expected)
		}
	}
	r := s.Dev.Do("GET", root+"/workspaces", nil)
	want(t, r, 200, "")
	var list struct {
		Items []struct {
			ID, Role string
			Counts   map[string]int
		}
	}
	r.Decode(&list)
	if len(list.Items) != 1 || list.Items[0].ID != s.W.ID || list.Items[0].Role != "developer" || list.Items[0].Counts != nil {
		t.Fatalf("unexpected member list %+v", list)
	}
	r = s.Adm.Do("GET", root+"/workspaces?limit=1", nil)
	want(t, r, 200, "")
	var page struct {
		Next string `json:"next_cursor"`
	}
	r.Decode(&page)
	if page.Next == "" {
		t.Fatal("missing next cursor")
	}
	want(t, s.Adm.Do("GET", root+"/workspaces?limit=1&cursor="+page.Next, nil), 200, "")
}

func TestS0_WS_3_S0_WS_4_S0_WS_5_S0_WS_6(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := root + "/workspaces/" + s.W.ID
	members := root + "/w/" + s.W.Slug + "/members"
	want(t, s.Adm.Do("PATCH", path, map[string]string{"slug": "different"}), 400, "bad_request")
	want(t, s.Adm.Do("PATCH", path, map[string]string{"name": "Renamed"}), 200, "")
	transition := func(name string) *apptest.Response {
		return s.Adm.Do("POST", path+"/"+name, nil, apptest.Confirm("workspace."+name, s.W.ID))
	}
	want(t, transition("resume"), 409, "invalid_state")
	want(t, transition("suspend"), 200, "")
	want(t, transition("suspend"), 409, "invalid_state")
	want(t, s.Dev.Do("GET", members, nil), 200, "")
	want(t, s.Dev.Do("POST", root+"/w/"+s.W.Slug+"/invites", map[string]string{"email": "new@test.local", "role": "observer"}), 409, "workspace_suspended")
	want(t, transition("resume"), 200, "")
	want(t, transition("delete"), 200, "")
	for _, name := range []string{"delete", "resume", "suspend"} {
		want(t, transition(name), 409, "workspace_deleted")
	}
	want(t, s.Dev.Do("GET", members, nil), 404, "not_found")
	want(t, s.Adm.Do("GET", members, nil), 200, "")
	want(t, s.Adm.Do("PATCH", path, map[string]string{"name": "Gone"}), 409, "workspace_deleted")
	want(t, transition("restore"), 200, "")
	want(t, transition("suspend"), 200, "")
	want(t, transition("delete"), 200, "")
	h.Clock().Advance(7 * 24 * time.Hour)
	want(t, transition("restore"), 409, "purge_due")
}

func TestS0_MEM_1_S0_MEM_2_S0_MEM_3_S0_MEM_5(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := root + "/w/" + s.W.Slug + "/members"
	dev := h.Read(t, "SELECT id FROM users WHERE email = ?", "dev@test.local")[0]["id"].(string)
	obs := h.Read(t, "SELECT id FROM users WHERE email = ?", "obs@test.local")[0]["id"].(string)
	want(t, s.Dev.Do("DELETE", path+"/"+dev, nil, apptest.Confirm("member.remove", s.W.ID+":"+dev)), 403, "self_action")
	want(t, s.Adm.Do("POST", path+"/self", map[string]string{"role": "developer"}, apptest.Confirm("member.self", s.W.ID)), 200, "")
	want(t, s.Adm.Do("POST", path+"/self", map[string]string{"role": "developer"}, apptest.Confirm("member.self", s.W.ID)), 200, "")
	if rows := h.Read(t, "SELECT id FROM audit_log WHERE action = 'member.self_add'"); len(rows) != 1 {
		t.Fatalf("self-add audits = %d", len(rows))
	}
	want(t, s.Dev.Do("PATCH", path+"/"+obs, map[string]string{"role": "developer"}, apptest.Confirm("member.update", s.W.ID+":"+obs)), 200, "")
	want(t, s.Adm.Do("DELETE", path+"/"+dev, nil, apptest.Confirm("member.remove", s.W.ID+":"+dev)), 204, "")
	want(t, s.Dev.Do("GET", path, nil), 404, "not_found")
}

func TestS0_INV_1_S0_INV_2_S0_INV_3_S0_INV_4_S0_INV_5_S0_INV_7_S0_INV_8_S0_INV_9_S0_AUTH_13(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := root + "/w/" + s.W.Slug + "/invites"
	invite := func(email string) *apptest.Response {
		return s.Dev.Do("POST", path, map[string]string{"email": email, "role": "observer"}, apptest.Confirm("invite.create", s.W.ID))
	}
	r := invite(" Joined@Test.Local ")
	want(t, r, 201, "")
	var v struct {
		Link   string
		Invite struct{ ID string }
	}
	r.Decode(&v)
	_, token, _ := strings.Cut(v.Link, "#")
	if !strings.HasPrefix(v.Link, h.URL()+"/invite#wti_") || len(token) != 47 {
		t.Fatal("unexpected invite link format")
	}
	want(t, invite("joined@test.local"), 409, "invite_exists")
	want(t, invite("obs@test.local"), 409, "already_member")
	want(t, s.Dev.Do("GET", path, nil), 200, "")
	anon := h.Anon()
	want(t, anon.Do("POST", root+"/join/view", map[string]string{"token": token}), 200, "")
	body := map[string]string{"token": token, "name": "Joined", "password": apptest.Password}
	want(t, anon.Do("POST", root+"/join/accept", body, apptest.CrossOrigin()), 403, "cross_origin")
	want(t, anon.Do("POST", root+"/join/accept", body), 201, "")
	want(t, anon.Do("GET", root+"/me", nil), 200, "")
	want(t, h.Anon().Do("POST", root+"/join/accept", body), 410, "invite_invalid")
	rows := h.Read(t, "SELECT ip FROM audit_log WHERE action = 'invite.accept' AND workspace_id = ?", s.W.ID)
	if len(rows) != 1 || rows[0]["ip"] == "" {
		t.Fatal("invite accept audit missing IP")
	}
	if strings.Contains(h.Logs(), token) || len(h.Read(t, "SELECT id FROM audit_log WHERE instr(meta, ?) > 0", token)) != 0 {
		t.Fatal("invite token leaked")
	}
}

func TestS0_INV_6_signedIn(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := root + "/w/" + s.W.Slug + "/invites"
	r := s.Dev.Do("POST", path, map[string]string{"email": "other@test.local", "role": "observer"}, apptest.Confirm("invite.create", s.W.ID))
	want(t, r, 201, "")
	var v struct{ Link string }
	r.Decode(&v)
	_, token, _ := strings.Cut(v.Link, "#")
	body := map[string]string{"token": token}
	want(t, s.Obs.Do("POST", root+"/join/accept", body), 403, "invite_email_mismatch")
	want(t, s.Other.Do("POST", root+"/join/accept", map[string]string{"token": token, "name": "Other"}), 400, "validation")
	sessions := func() int64 {
		return h.Read(t, "SELECT count(*) AS n FROM sessions s JOIN users u ON u.id=s.user_id WHERE u.email='other@test.local' AND s.revoked_ms IS NULL")[0]["n"].(int64)
	}
	before := sessions()
	accepted := s.Other.Do("POST", root+"/join/accept", body)
	want(t, accepted, 200, "")
	if accepted.Header("Set-Cookie") != "" || sessions() != before {
		t.Fatalf("signed-in accept replaced the session: cookie %q, sessions %d -> %d", accepted.Header("Set-Cookie"), before, sessions())
	}
	want(t, s.Other.Do("GET", root+"/me", nil), 200, "")
}

func TestS0_AUTH_14_joinLimits(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	for path, n := range map[string]int{"view": 30, "accept": 10} {
		body := map[string]string{"token": "unknown"}
		if path == "accept" {
			body["name"] = "Invitee"
			body["password"] = apptest.Password
		}
		for range n {
			want(t, h.Anon().Do("POST", root+"/join/"+path, body), 404, "not_found")
		}
		want(t, h.Anon().Do("POST", root+"/join/"+path, body), 429, "rate_limited")
	}
}

func TestS0_INV_7_concurrent(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	r := s.Adm.Do("POST", root+"/workspace-invites", map[string]string{"email": "second@test.local"}, apptest.Confirm("workspace_invite.create", "hub"))
	want(t, r, 201, "")
	var response struct{ Link string }
	r.Decode(&response)
	_, token, _ := strings.Cut(response.Link, "#")
	body := map[string]string{"token": token, "name": "Second owner", "password": apptest.Password, "workspace_name": "Second"}
	results := make(chan int, 2)
	start := make(chan struct{})
	for range 2 {
		c := h.Anon()
		go func() { <-start; results <- c.Do("POST", root+"/join/accept", body).Status() }()
	}
	close(start)
	a, b := <-results, <-results
	if min(a, b) != 201 || max(a, b) != 410 {
		t.Fatalf("concurrent accepts returned %d and %d", a, b)
	}
	if rows := h.Read(t, "SELECT id FROM users WHERE email='second@test.local' AND is_admin=0"); len(rows) != 1 {
		t.Fatal("new owner account missing")
	}
	if rows := h.Read(t, "SELECT id FROM workspaces WHERE name='Second'"); len(rows) != 1 {
		t.Fatalf("workspaces created = %d, want 1", len(rows))
	}
}

func TestS0_AUTH_14_inviteLimit(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := root + "/w/" + s.W.Slug + "/invites"
	for range 20 {
		want(t, s.Dev.Do("POST", path, map[string]string{"email": "obs@test.local", "role": "developer"},
			apptest.Confirm("invite.create", s.W.ID)), 409, "already_member")
	}
	want(t, s.Dev.Do("POST", path, map[string]string{"email": "obs@test.local", "role": "developer"}), 429, "rate_limited")
}
