package account_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type apiToken struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	CanDelete   bool     `json:"can_delete"`
	ExpiresMS   *int64   `json:"expires_ms"`
	LastUsedMS  *int64   `json:"last_used_ms"`
	User        struct{ Email string }
	Workspace   struct{ Slug string }
}

func tokenBody(ws, name string, keys []string, days any) map[string]any {
	return map[string]any{"workspace_id": ws, "name": name, "permissions": keys, "can_delete": false, "expires_days": days}
}

// makeToken creates a token through the API and returns it with the option that signs a request with it.
func makeToken(t *testing.T, c *apptest.Client, ws, name string, keys []string, days any) (apiToken, apptest.ReqOption) {
	t.Helper()
	r := c.Do("POST", root+"account/tokens", tokenBody(ws, name, keys, days), apptest.Confirm("token.create", ws))
	want(t, r, 201, "")
	var out struct {
		Secret string
		Token  apiToken
	}
	r.Decode(&out)
	return out.Token, apptest.Header("Authorization", "Bearer "+out.Secret)
}

func listTokens(t *testing.T, c *apptest.Client, path string) []apiToken {
	t.Helper()
	r := c.Do("GET", path, nil)
	want(t, r, 200, "")
	var list struct{ Items []apiToken }
	r.Decode(&list)
	return list.Items
}

func TestS26_TOK_1_S26_TOK_2_S26_TOK_4_CreateToken(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := root + "account/tokens"
	good := tokenBody(s.W.ID, " Deploy ", []string{"sites.manage", "maintenance.manage"}, 90)
	want(t, s.Dev.Do("POST", path, good), 403, "confirm_required")
	// A confirmation given for another workspace does not make a token here.
	want(t, s.Dev.Do("POST", path, good, apptest.Confirm("token.create", s.W2.ID)), 403, "confirm_invalid")

	r := s.Dev.Do("POST", path, good, apptest.Confirm("token.create", s.W.ID))
	want(t, r, 201, "")
	var out struct {
		Secret string
		Token  apiToken
	}
	r.Decode(&out)
	if !regexp.MustCompile(`^wtp_[A-Za-z0-9_-]{43}$`).MatchString(out.Secret) {
		t.Fatal("the secret does not look like an API token")
	}
	if h.DatabaseHolds(out.Secret) {
		t.Fatal("the database holds the secret")
	}
	expires := h.Clock().Now().Add(90 * 24 * time.Hour).UnixMilli()
	if out.Token.Name != "Deploy" || len(out.Token.Permissions) != 2 || out.Token.CanDelete ||
		out.Token.ExpiresMS == nil || *out.Token.ExpiresMS != expires || out.Token.Workspace.Slug != s.W.Slug {
		t.Fatalf("created token = %+v", out.Token)
	}
	if s.Dev.Do("GET", path, nil).Contains(out.Secret) {
		t.Fatal("the list shows the secret")
	}

	for name, tc := range map[string]struct {
		client *apptest.Client
		body   map[string]any
		field  string
	}{
		"a permission tokens cannot use":  {s.Dev, tokenBody(s.W.ID, "x", []string{"members.manage"}, 30), "permissions"},
		"an unknown permission":           {s.Dev, tokenBody(s.W.ID, "x", []string{"everything"}, 30), "permissions"},
		"a permission the member lacks":   {s.Obs, tokenBody(s.W.ID, "x", []string{"sites.manage"}, 30), "permissions"},
		"a lifetime that is not offered":  {s.Dev, tokenBody(s.W.ID, "x", []string{}, 31), "expires_days"},
		"a name of nothing but the space": {s.Dev, tokenBody(s.W.ID, " ", []string{}, 30), "name"},
	} {
		r := tc.client.Do("POST", path, tc.body, apptest.Confirm("token.create", s.W.ID))
		var envelope struct{ Fields map[string]any }
		r.Decode(&envelope)
		if r.Status() != 400 || r.Code() != "validation" || envelope.Fields[tc.field] == nil {
			t.Errorf("%s: %d %s %v", name, r.Status(), r.Code(), envelope.Fields)
		}
	}
	want(t, s.Other.Do("POST", path, good, apptest.Confirm("token.create", s.W.ID)), 404, "not_found")
	want(t, s.Dev.Do("POST", path, tokenBody(s.W.ID, "x", make([]string, 4096), 30), apptest.Confirm("token.create", s.W.ID)), 413, "")
}

func TestS26_TOK_1_CreateNeedsTheCodeOfTwoFactorSignIn(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	secret, _ := h.EnableTOTP(s.Dev)
	body := map[string]string{"password": apptest.Password, "action": "token.create", "target": s.W.ID}
	r := s.Dev.Do("POST", root+"auth/confirm", body)
	if r.Status() == 200 {
		t.Fatal("the password alone confirmed a token")
	}
	want(t, s.Dev.Do("POST", root+"account/tokens", tokenBody(s.W.ID, "x", []string{}, nil),
		apptest.ConfirmTOTP("token.create", s.W.ID, secret)), 201, "")
}

func TestS26_TOK_3_S26_TOK_4_LimitAndExpiry(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	sites := root + "w/" + s.W.Slug + "/sites"
	_, short := makeToken(t, s.Dev, s.W.ID, "short", []string{}, 30)
	var forever apptest.ReqOption
	for range 4 {
		_, forever = makeToken(t, s.Dev, s.W.ID, "forever", []string{}, nil)
	}
	sixth := tokenBody(s.W.ID, "sixth", []string{}, nil)
	want(t, s.Dev.Do("POST", root+"account/tokens", sixth, apptest.Confirm("token.create", s.W.ID)), 409, "token_limit")
	makeToken(t, s.Obs, s.W.ID, "of another member", []string{}, nil)
	want(t, h.Anon().Do("GET", sites, nil, short), 200, "")

	h.Clock().Advance(30 * 24 * time.Hour)
	want(t, h.Anon().Do("GET", sites, nil, short), 401, "unauthenticated")
	want(t, h.Anon().Do("GET", sites, nil, forever), 200, "")
	s.Dev = h.Login("dev@test.local", apptest.Password)
	makeToken(t, s.Dev, s.W.ID, "in place of the expired one", []string{}, nil)
	if n := len(listTokens(t, s.Dev, root+"account/tokens")); n != 6 {
		t.Fatalf("%d tokens listed, want 5 and the expired one", n)
	}
	h.Clock().Advance(30*24*time.Hour + time.Minute)
	if err := h.RunJob("sessions_gc"); err != nil {
		t.Fatal(err)
	}
	if left := h.Read(t, "SELECT id FROM api_tokens WHERE expires_ms IS NOT NULL"); len(left) != 0 {
		t.Fatal("a token that expired 30 days ago is kept")
	}
}

func TestS26_TOK_5_S26_TOK_6_LastUseAndRevocation(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	sites := root + "w/" + s.W.Slug + "/sites"
	created, token := makeToken(t, s.Dev, s.W.ID, "script", []string{}, nil)
	want(t, h.Anon().Do("GET", sites, nil, token), 200, "")
	used := h.Clock().Now().UnixMilli()
	h.Restart() // The use is written in the background; a stop waits for it.
	mine := listTokens(t, s.Dev, root+"account/tokens")
	if len(mine) != 1 || mine[0].LastUsedMS == nil || *mine[0].LastUsedMS != used {
		t.Fatalf("last use = %+v, want %d", mine, used)
	}

	const replacement = "a replacement password"
	want(t, s.Dev.Do("POST", root+"account/password", map[string]string{"current": apptest.Password, "new": replacement}), 204, "")
	want(t, s.Dev.Do("POST", root+"auth/logout-all", nil), 204, "")
	want(t, h.Anon().Do("GET", sites, nil, token), 200, "")

	s.Dev = h.Login("dev@test.local", replacement)
	want(t, s.Obs.Do("DELETE", root+"account/tokens/"+created.ID, nil), 404, "not_found")
	want(t, h.Anon().Do("GET", sites, nil, token), 200, "")
	want(t, s.Dev.Do("DELETE", root+"account/tokens/"+created.ID, nil), 204, "")
	want(t, h.Anon().Do("GET", sites, nil, token), 401, "unauthenticated")
	want(t, s.Dev.Do("DELETE", root+"account/tokens/"+created.ID, nil), 404, "not_found")
}

func TestS26_TOK_7_LostAccess(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	sites := root + "w/" + s.W.Slug + "/sites"
	_, dev := makeToken(t, s.Dev, s.W.ID, "script", []string{}, nil)
	_, observer := makeToken(t, s.Obs, s.W.ID, "script", []string{}, nil)
	h.Exec(t, "UPDATE users SET disabled = 1 WHERE email = 'dev@test.local'")
	want(t, h.Anon().Do("GET", sites, nil, dev), 401, "unauthenticated")
	h.Exec(t, "UPDATE users SET disabled = 0 WHERE email = 'dev@test.local'")
	want(t, h.Anon().Do("GET", sites, nil, dev), 200, "")

	id := h.Read(t, "SELECT id FROM users WHERE email = 'obs@test.local'")[0]["id"].(string)
	want(t, s.Dev.Do("DELETE", root+"w/"+s.W.Slug+"/members/"+id, nil, apptest.Confirm("member.remove", s.W.ID+":"+id)), 204, "")
	want(t, h.Anon().Do("GET", sites, nil, observer), 401, "unauthenticated")
	if rows := h.Read(t, "SELECT id FROM api_tokens WHERE user_id = ?", id); len(rows) != 0 {
		t.Fatal("a removed member keeps a token")
	}
}

func TestS26_OWN_1_S26_AUD_1_OwnerAndAudit(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := root + "w/" + s.W.Slug
	created, token := makeToken(t, s.Dev, s.W.ID, "deploy script", workspaces.TokenPermissions, 365)
	elsewhere, _ := makeToken(t, s.Other, s.W2.ID, "of another workspace", []string{}, nil)
	want(t, h.Anon().Do("POST", base+"/groups", map[string]string{"name": "Shops"}, token), 201, "")
	want(t, s.Dev.Do("GET", base+"/tokens", nil), 403, "forbidden")

	h.Exec(t, "UPDATE workspace_members SET role = 'owner' WHERE user_id = (SELECT id FROM users WHERE email = 'obs@test.local')")
	owned := listTokens(t, s.Obs, base+"/tokens")
	if len(owned) != 1 || owned[0].User.Email != "dev@test.local" || owned[0].Name != "deploy script" {
		t.Fatalf("the owner sees %+v", owned)
	}
	want(t, s.Obs.Do("DELETE", base+"/tokens/"+elsewhere.ID, nil), 404, "not_found")
	want(t, s.Obs.Do("DELETE", base+"/tokens/"+created.ID, nil), 204, "")
	want(t, h.Anon().Do("GET", base+"/sites", nil, token), 401, "unauthenticated")

	r := s.Obs.Do("GET", base+"/audit", nil)
	want(t, r, 200, "")
	var audit struct {
		Items []struct {
			Action string
			Token  *string
			Actor  struct{ Email string }
			Meta   struct {
				Name        string
				Permissions []string
				CanDelete   *bool  `json:"can_delete"`
				ExpiresMS   *int64 `json:"expires_ms"`
			}
		}
	}
	r.Decode(&audit)
	seen := map[string]bool{}
	for _, e := range audit.Items {
		seen[e.Action] = true
		switch {
		case strings.HasPrefix(e.Action, "group."):
			if e.Token == nil || *e.Token != "deploy script" || e.Actor.Email != "dev@test.local" {
				t.Errorf("an action of the token is audited as %+v", e)
			}
		case strings.HasPrefix(e.Action, "token."):
			if e.Token != nil || e.Meta.Name != "deploy script" || len(e.Meta.Permissions) != len(workspaces.TokenPermissions) ||
				e.Meta.CanDelete == nil || e.Meta.ExpiresMS == nil {
				t.Errorf("%s is audited as %+v", e.Action, e)
			}
		}
	}
	if !seen["token.create"] || !seen["token.revoke"] || !seen["group.create"] {
		t.Fatalf("audited: %v", seen)
	}
}

func TestS26_ACC_7_RequestLimit(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	groups := root + "w/" + s.W.Slug + "/groups"
	_, busy := makeToken(t, s.Dev, s.W.ID, "busy", []string{}, nil)
	_, calm := makeToken(t, s.Dev, s.W.ID, "calm", []string{}, nil)
	client := h.Anon()
	for i := range 120 {
		if r := client.Do("GET", groups, nil, busy); r.Status() != 200 {
			t.Fatalf("request %d: %d %s", i+1, r.Status(), r.Code())
		}
	}
	r := client.Do("GET", groups, nil, busy)
	want(t, r, 429, "rate_limited")
	if r.Header("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	want(t, client.Do("GET", groups, nil, calm), 200, "")
	want(t, s.Dev.Do("GET", groups, nil), 200, "")
	h.Clock().Advance(time.Minute)
	want(t, client.Do("GET", groups, nil, busy), 200, "")
}
