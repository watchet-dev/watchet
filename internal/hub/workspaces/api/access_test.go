package api_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// team is the Stage 6 fixture: the seed workspace W with dev made its owner by a hub admin transfer, the
// observer, and helpers to reach them.
type team struct {
	t    *testing.T
	h    *apptest.Hub
	s    apptest.Seed
	base string
}

func newTeam(t *testing.T) team {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	tm := team{t, h, s, root + "/w/" + s.W.Slug}
	dev := tm.user("dev@test.local")
	want(t, s.Adm.Do("POST", root+"/workspaces/"+s.W.ID+"/owner", map[string]string{"user_id": dev},
		apptest.Confirm("workspace.owner", s.W.ID)), 200, "")
	return tm
}

func (tm team) user(email string) string {
	tm.t.Helper()
	return tm.h.Read(tm.t, "SELECT id FROM users WHERE email = ?", email)[0]["id"].(string)
}

// link creates an invite and returns its token.
func link(t *testing.T, r *apptest.Response) string {
	t.Helper()
	want(t, r, 201, "")
	var v struct{ Link string }
	r.Decode(&v)
	_, token, _ := strings.Cut(v.Link, "#")
	return token
}

// join invites email as a developer with keys (nil: the defaults) and signs the new account in.
func (tm team) join(email string, keys []string) (*apptest.Client, string) {
	tm.t.Helper()
	body := map[string]any{"email": email, "role": "developer"}
	if keys != nil {
		body["permissions"] = keys
	}
	token := link(tm.t, tm.s.Dev.Do("POST", tm.base+"/invites", body, apptest.Confirm("invite.create", tm.s.W.ID)))
	want(tm.t, tm.h.Anon().Do("POST", root+"/join/accept", map[string]string{"token": token, "name": "Joined", "password": apptest.Password}), 201, "")
	return tm.h.Login(email, apptest.Password), tm.user(email)
}

// grant sets a developer's keys as the owner.
func (tm team) grant(id, role string, keys []string) *apptest.Response {
	tm.t.Helper()
	return tm.s.Dev.Do("PATCH", tm.base+"/members/"+id, map[string]any{"role": role, "permissions": keys},
		apptest.Confirm("member.update", tm.s.W.ID+":"+id))
}

func (tm team) member(id string) (role string, keys []string) {
	tm.t.Helper()
	var page struct {
		Items []struct {
			User        struct{ ID string }
			Role        string
			Permissions []string
		}
	}
	tm.s.Dev.Do("GET", tm.base+"/members", nil).Decode(&page)
	for _, m := range page.Items {
		if m.User.ID == id {
			return m.Role, m.Permissions
		}
	}
	tm.t.Fatalf("member %s missing", id)
	return "", nil
}

func (tm team) notices(kind, workspaceID string) int64 {
	tm.t.Helper()
	return tm.h.Read(tm.t, "SELECT count(*) AS n FROM incidents WHERE kind = ? AND point = 1 AND workspace_id = ?", kind, workspaceID)[0]["n"].(int64)
}

func without(key string) []string {
	return slices.DeleteFunc(slices.Clone(workspaces.AllPermissions), func(k string) bool { return k == key })
}

func TestS6_PERM_1_UnknownPermissionRejected(t *testing.T) {
	tm := newTeam(t)
	obs := tm.user("obs@test.local")
	want(t, tm.grant(obs, "developer", []string{"servers.manage", "root"}), 400, "validation")
	want(t, tm.s.Dev.Do("POST", tm.base+"/invites", map[string]any{"email": "x@test.local", "role": "developer", "permissions": []string{"root"}},
		apptest.Confirm("invite.create", tm.s.W.ID)), 400, "validation")
}

func TestS6_PERM_2_KeysGateTheirRoutes(t *testing.T) {
	tm := newTeam(t)
	lim, id := tm.join("lim@test.local", []string{})
	obs := tm.user("obs@test.local")
	probes := []struct {
		key, method, path string
		body              any
		confirm           [2]string
		// The holder's answer: the route's own result, or not_found from the handler for a missing record, which
		// only a request that passed the permission gate can reach.
		status int
		code   string
	}{
		{workspaces.PermMembersManage, "PATCH", "/members/" + obs, map[string]string{"role": "observer"}, [2]string{"member.update", tm.s.W.ID + ":" + obs}, 200, ""},
		{workspaces.PermInvitesManage, "GET", "/invites", nil, [2]string{}, 200, ""},
		{workspaces.PermServersManage, "PATCH", "/servers/missing", map[string]string{"name": "x"}, [2]string{}, 404, "not_found"},
		{workspaces.PermServersCommands, "POST", "/servers/missing/commands", map[string]any{"name": "agent.info", "args": map[string]any{}}, [2]string{}, 404, "not_found"},
		{workspaces.PermSitesManage, "DELETE", "/sites/missing", nil, [2]string{}, 404, "not_found"},
		{workspaces.PermHeartbeatsManage, "DELETE", "/heartbeats/missing", nil, [2]string{}, 404, "not_found"},
		{workspaces.PermErrorsProjects, "PATCH", "/errors/projects/missing", map[string]string{"name": "x"}, [2]string{}, 404, "not_found"},
		{workspaces.PermErrorsTriage, "PATCH", "/errors/issues/missing", map[string]string{"status": "resolved"}, [2]string{}, 404, "not_found"},
		{workspaces.PermAlertsManage, "DELETE", "/channels/missing", nil, [2]string{}, 404, "not_found"},
		{workspaces.PermBackupsManage, "POST", "/backups/jobs/missing/run", nil, [2]string{}, 404, "not_found"},
		{workspaces.PermBackupsRestore, "POST", "/backups/repos/missing/read-token", nil, [2]string{"backup.read_access", "missing"}, 404, "not_found"},
		{workspaces.PermMembersRemove, "DELETE", "/members/" + obs, nil, [2]string{"member.remove", tm.s.W.ID + ":" + obs}, 204, ""},
	}
	for _, p := range probes {
		call := func(c *apptest.Client) *apptest.Response {
			var opts []apptest.ReqOption
			if p.confirm[0] != "" {
				opts = append(opts, apptest.Confirm(p.confirm[0], p.confirm[1]))
			}
			return c.Do(p.method, tm.base+p.path, p.body, opts...)
		}
		want(t, call(tm.s.Obs), 403, "forbidden")
		want(t, tm.grant(id, "developer", without(p.key)), 200, "")
		want(t, call(lim), 403, "forbidden")
		want(t, tm.grant(id, "developer", []string{p.key}), 200, "")
		if r := call(lim); r.Status() != p.status || r.Code() != p.code {
			t.Fatalf("%s: holder got %d %s, want %d %s", p.key, r.Status(), r.Code(), p.status, p.code)
		}
	}
}

func TestS6_PERM_3_EffectiveKeys(t *testing.T) {
	tm := newTeam(t)
	lim, id := tm.join("lim@test.local", []string{"sites.manage"})
	me := func(c *apptest.Client) (string, []string) {
		var v struct {
			Memberships []struct {
				Workspace   struct{ Slug string }
				Role        string
				Permissions []string
			}
		}
		c.Do("GET", root+"/me", nil).Decode(&v)
		for _, m := range v.Memberships {
			if m.Workspace.Slug == tm.s.W.Slug {
				return m.Role, m.Permissions
			}
		}
		return "", nil
	}
	if role, keys := me(tm.s.Dev); role != "owner" || !slices.Equal(keys, workspaces.AllPermissions) {
		t.Fatalf("owner /me = %s %v", role, keys)
	}
	if role, keys := me(tm.s.Obs); role != "observer" || len(keys) != 0 || keys == nil {
		t.Fatalf("observer /me = %s %v", role, keys)
	}
	if role, keys := me(lim); role != "developer" || !slices.Equal(keys, []string{"sites.manage"}) {
		t.Fatalf("developer /me = %s %v", role, keys)
	}
	// An observer's stored grants are cleared, whatever the request carries.
	want(t, tm.grant(id, "observer", []string{"sites.manage"}), 200, "")
	if _, keys := tm.member(id); len(keys) != 0 {
		t.Fatalf("observer keys = %v", keys)
	}
}

func TestS6_PERM_4_NoEscalation(t *testing.T) {
	tm := newTeam(t)
	lim, id := tm.join("lim@test.local", []string{workspaces.PermMembersManage})
	obs := tm.user("obs@test.local")
	owner := tm.user("dev@test.local")
	patch := func(target string, body map[string]any) *apptest.Response {
		return lim.Do("PATCH", tm.base+"/members/"+target, body, apptest.Confirm("member.update", tm.s.W.ID+":"+target))
	}
	want(t, patch(obs, map[string]any{"role": "developer", "permissions": []string{"servers.manage"}}), 403, "permission_escalation")
	want(t, patch(obs, map[string]any{"role": "developer", "permissions": []string{"members.manage"}}), 200, "")
	// A key the actor lacks keeps its state: lim cannot take servers.manage away either.
	want(t, tm.grant(obs, "developer", []string{"members.manage", "servers.manage"}), 200, "")
	want(t, patch(obs, map[string]any{"role": "developer", "permissions": []string{"servers.manage"}}), 200, "")
	want(t, patch(obs, map[string]any{"role": "developer", "permissions": []string{}}), 403, "permission_escalation")
	want(t, patch(obs, map[string]any{"role": "observer"}), 403, "permission_escalation")
	if role, keys := tm.member(obs); role != "developer" || !slices.Equal(keys, []string{"servers.manage"}) {
		t.Fatalf("refused demotion changed the member: %s %v", role, keys)
	}
	want(t, patch(id, map[string]any{"role": "developer", "permissions": []string{"members.manage"}}), 403, "self_action")
	want(t, patch(owner, map[string]any{"role": "observer"}), 403, "owner_protected")
}

func TestS6_PERM_5_InviteCarriesPermissions(t *testing.T) {
	tm := newTeam(t)
	_, id := tm.join("exact@test.local", []string{"sites.manage", "errors.triage"})
	if _, keys := tm.member(id); !slices.Equal(keys, []string{"sites.manage", "errors.triage"}) {
		t.Fatalf("exact keys = %v", keys)
	}
	_, id = tm.join("default@test.local", nil)
	if _, keys := tm.member(id); !slices.Equal(keys, without(workspaces.PermBackupsRestore)) {
		t.Fatalf("default keys = %v", keys)
	}
	lim, _ := tm.join("lim@test.local", []string{workspaces.PermInvitesManage})
	r := lim.Do("POST", tm.base+"/invites", map[string]any{"email": "a@test.local", "role": "developer"}, apptest.Confirm("invite.create", tm.s.W.ID))
	want(t, r, 201, "")
	var v struct {
		Invite struct{ Permissions []string }
	}
	r.Decode(&v)
	if !slices.Equal(v.Invite.Permissions, []string{workspaces.PermInvitesManage}) {
		t.Fatalf("inviter-bound defaults = %v", v.Invite.Permissions)
	}
	want(t, lim.Do("POST", tm.base+"/invites", map[string]any{"email": "b@test.local", "role": "developer", "permissions": []string{"servers.manage"}},
		apptest.Confirm("invite.create", tm.s.W.ID)), 403, "permission_escalation")
}

func TestS6_OWN_2_OwnerCannotBeRemovedOrDemoted(t *testing.T) {
	tm := newTeam(t)
	lim, _ := tm.join("lim@test.local", workspaces.AllPermissions)
	owner := tm.user("dev@test.local")
	want(t, lim.Do("PATCH", tm.base+"/members/"+owner, map[string]string{"role": "observer"},
		apptest.Confirm("member.update", tm.s.W.ID+":"+owner)), 403, "owner_protected")
	want(t, lim.Do("DELETE", tm.base+"/members/"+owner, nil, apptest.Confirm("member.remove", tm.s.W.ID+":"+owner)), 403, "owner_protected")
	want(t, tm.s.Adm.Do("POST", tm.base+"/members/self", map[string]string{"role": "developer"}, apptest.Confirm("member.self", tm.s.W.ID)), 200, "")
	want(t, tm.s.Adm.Do("DELETE", tm.base+"/members/"+owner, nil, apptest.Confirm("member.remove", tm.s.W.ID+":"+owner)), 403, "owner_protected")
	if role, _ := tm.member(owner); role != "owner" {
		t.Fatalf("owner role = %s", role)
	}
}

func TestS6_OWN_3_OwnerTransfersToAnyMember(t *testing.T) {
	tm := newTeam(t)
	owner, obs := tm.user("dev@test.local"), tm.user("obs@test.local")
	transfer := func(c *apptest.Client, target string) *apptest.Response {
		return c.Do("POST", tm.base+"/owner", map[string]string{"user_id": target}, apptest.Confirm("owner.transfer", tm.s.W.ID+":"+target))
	}
	want(t, tm.s.Dev.Do("POST", tm.base+"/owner", map[string]string{"user_id": obs}), 403, "confirm_required")
	want(t, transfer(tm.s.Dev, obs), 200, "")
	if role, _ := tm.member(obs); role != "owner" {
		t.Fatalf("new owner role = %s", role)
	}
	role, keys := tm.member(owner)
	if role != "developer" || !slices.Equal(keys, workspaces.AllPermissions) {
		t.Fatalf("previous owner = %s %v", role, keys)
	}
	want(t, transfer(tm.s.Dev, owner), 403, "forbidden")
	want(t, transfer(tm.s.Obs, obs), 403, "self_action")
	want(t, transfer(tm.s.Obs, tm.user("other@test.local")), 404, "not_found")
}

func TestS6_OWN_4_AdminCreateMakesTheAdminOwner(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	r := s.Adm.Do("POST", root+"/workspaces", map[string]string{"name": "Own", "slug": "own"})
	want(t, r, 201, "")
	var ws struct{ ID string }
	r.Decode(&ws)
	rows := h.Read(t, "SELECT m.role FROM workspace_members m JOIN users u ON u.id = m.user_id WHERE m.workspace_id = ? AND u.email = ?", ws.ID, apptest.AdminEmail)
	if len(rows) != 1 || rows[0]["role"] != "owner" {
		t.Fatalf("admin membership = %v", rows)
	}
	if n := h.Read(t, "SELECT count(*) AS n FROM incidents WHERE workspace_id = ?", ws.ID)[0]["n"].(int64); n != 0 {
		t.Fatalf("creating a workspace raised %d notices", n)
	}
}

func TestS6_INV_1_HubAdminInviteIsGone(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	for _, method := range []string{"POST", "DELETE"} {
		if r := s.Adm.Do(method, root+"/invites", map[string]string{"email": "x@test.local"}); r.Status() != 404 && r.Status() != 405 {
			t.Fatalf("%s /invites = %d", method, r.Status())
		}
	}
}

func TestS6_INV_2_InviterMustKeepTheKey(t *testing.T) {
	tm := newTeam(t)
	lim, id := tm.join("lim@test.local", []string{workspaces.PermInvitesManage, workspaces.PermSitesManage})
	invite := func(email, role string, keys []string) string {
		return link(t, lim.Do("POST", tm.base+"/invites", map[string]any{"email": email, "role": role, "permissions": keys}, apptest.Confirm("invite.create", tm.s.W.ID)))
	}
	accept := func(token, name string) *apptest.Response {
		return tm.h.Anon().Do("POST", root+"/join/accept", map[string]string{"token": token, "name": name, "password": apptest.Password})
	}
	keyed := invite("keyed@test.local", "developer", []string{workspaces.PermSitesManage})
	plain := invite("plain@test.local", "observer", []string{})
	// The inviter loses a key the invite grants: that invite dies, the others stay.
	want(t, tm.grant(id, "developer", []string{workspaces.PermInvitesManage}), 200, "")
	want(t, accept(keyed, "Keyed"), 410, "invite_invalid")
	want(t, tm.h.Anon().Do("POST", root+"/join/view", map[string]string{"token": plain}), 200, "")
	// The inviter loses invites.manage: every invite they issued dies.
	want(t, tm.grant(id, "developer", []string{}), 200, "")
	want(t, tm.h.Anon().Do("POST", root+"/join/view", map[string]string{"token": plain}), 410, "invite_invalid")
	want(t, accept(plain, "Plain"), 410, "invite_invalid")
	if n := len(tm.h.Read(t, "SELECT id FROM users WHERE email IN ('keyed@test.local', 'plain@test.local')")); n != 0 {
		t.Fatalf("refused accepts created %d accounts", n)
	}
}

func newWorkspaceInvite(t *testing.T, s apptest.Seed, email string) string {
	t.Helper()
	return link(t, s.Adm.Do("POST", root+"/workspace-invites", map[string]string{"email": email}, apptest.Confirm("workspace_invite.create", "hub")))
}

func TestS6_INV_3_NewWorkspaceInvite(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	token := newWorkspaceInvite(t, s, "founder@test.local")
	var view struct {
		Kind      string
		Role      string
		Workspace *struct{}
	}
	r := h.Anon().Do("POST", root+"/join/view", map[string]string{"token": token})
	want(t, r, 200, "")
	r.Decode(&view)
	if view.Kind != "new_workspace" || view.Role != "owner" || view.Workspace != nil {
		t.Fatalf("view = %+v", view)
	}
	c := h.Anon()
	want(t, c.Do("POST", root+"/join/accept", map[string]string{"token": token, "name": "Founder", "password": apptest.Password}), 400, "validation")
	want(t, c.Do("POST", root+"/join/accept", map[string]string{
		"token": token, "name": "Founder", "password": apptest.Password,
		"workspace_name": "Acme Corp", "workspace_slug": "acme",
	}), 201, "")
	rows := h.Read(t, `SELECT m.role, u.is_admin FROM workspace_members m JOIN users u ON u.id = m.user_id
		JOIN workspaces w ON w.id = m.workspace_id WHERE w.slug = 'acme' AND w.name = 'Acme Corp'`)
	if len(rows) != 1 || rows[0]["role"] != "owner" || rows[0]["is_admin"] != int64(0) {
		t.Fatalf("new workspace members = %v", rows)
	}
	want(t, c.Do("GET", root+"/w/acme/members", nil), 200, "")
	// Signed in: an existing account names a workspace and owns it.
	token = newWorkspaceInvite(t, s, "obs@test.local")
	want(t, s.Obs.Do("POST", root+"/join/accept", map[string]string{"token": token, "workspace_name": "Obs Lab"}), 200, "")
	if rows := h.Read(t, "SELECT m.role FROM workspace_members m JOIN workspaces w ON w.id = m.workspace_id WHERE w.slug = 'obs-lab'"); len(rows) != 1 || rows[0]["role"] != "owner" {
		t.Fatalf("signed-in owner = %v", rows)
	}
}

func TestS6_INV_4_TakenSlugCreatesNothing(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	token := newWorkspaceInvite(t, s, "late@test.local")
	r := h.Anon().Do("POST", root+"/join/accept", map[string]string{
		"token": token, "name": "Late", "password": apptest.Password,
		"workspace_name": "Taken", "workspace_slug": s.W.Slug,
	})
	want(t, r, 409, "slug_taken")
	var body struct {
		Fields map[string]struct{ Code string }
	}
	r.Decode(&body)
	if body.Fields["workspace_slug"].Code != "taken" {
		t.Fatalf("fields = %+v", body.Fields)
	}
	if n := len(h.Read(t, "SELECT id FROM users WHERE email = 'late@test.local'")) + len(h.Read(t, "SELECT id FROM workspaces WHERE name = 'Taken'")); n != 0 {
		t.Fatal("a refused accept left rows behind")
	}
	want(t, h.Anon().Do("POST", root+"/join/view", map[string]string{"token": token}), 200, "")
}

func TestS6_INV_5_RetriedAcceptCreatesOneWorkspace(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	token := newWorkspaceInvite(t, s, "obs@test.local")
	body := map[string]string{"token": token, "workspace_name": "Once", "workspace_slug": "once"}
	want(t, s.Obs.Do("POST", root+"/join/accept", body), 200, "")
	before := h.Read(t, "SELECT id FROM workspaces WHERE slug = 'once'")
	want(t, s.Obs.Do("POST", root+"/join/accept", body), 200, "")
	after := h.Read(t, "SELECT id FROM workspaces WHERE name = 'Once'")
	if len(before) != 1 || len(after) != 1 || before[0]["id"] != after[0]["id"] {
		t.Fatalf("workspaces before %v after %v", before, after)
	}
	if n := len(h.Read(t, "SELECT user_id FROM workspace_members WHERE workspace_id = ?", after[0]["id"])); n != 1 {
		t.Fatalf("memberships = %d", n)
	}
	want(t, s.Other.Do("POST", root+"/join/accept", map[string]string{"token": token}), 410, "invite_invalid")
}

func TestS6_INV_6_NoInviteGrantsHubAdmin(t *testing.T) {
	tm := newTeam(t)
	tm.join("member@test.local", nil)
	c := tm.h.Anon()
	want(t, c.Do("POST", root+"/join/accept", map[string]string{
		"token": newWorkspaceInvite(t, tm.s, "founder@test.local"),
		"name":  "Founder", "password": apptest.Password, "workspace_name": "Founded",
	}), 201, "")
	r := tm.s.Adm.Do("POST", root+"/workspaces", map[string]string{"name": "Handover", "slug": "handover"})
	want(t, r, 201, "")
	var ws struct{ ID string }
	r.Decode(&ws)
	token := link(t, tm.s.Adm.Do("POST", root+"/workspaces/"+ws.ID+"/ownership-invite", map[string]string{"email": "heir@test.local"},
		apptest.Confirm("ownership_invite.create", ws.ID)))
	want(t, tm.h.Anon().Do("POST", root+"/join/accept", map[string]string{"token": token, "name": "Heir", "password": apptest.Password}), 201, "")
	if rows := tm.h.Read(t, "SELECT email FROM users WHERE is_admin = 1"); len(rows) != 1 || rows[0]["email"] != apptest.AdminEmail {
		t.Fatalf("admins = %v", rows)
	}
	// An admin-issued invite dies with its issuer's admin role.
	other := tm.user("other@test.local")
	setAdmin := func(on bool) {
		want(t, tm.s.Adm.Do("PATCH", root+"/users/"+other, map[string]bool{"is_admin": on}, apptest.Confirm("user.admin", other)), 200, "")
	}
	setAdmin(true)
	r = tm.s.Other.Do("POST", root+"/workspaces", map[string]string{"name": "Orphan", "slug": "orphan"})
	want(t, r, 201, "")
	r.Decode(&ws)
	founder := newWorkspaceInvite(t, apptest.Seed{Adm: tm.s.Other}, "late-founder@test.local")
	heir := link(t, tm.s.Other.Do("POST", root+"/workspaces/"+ws.ID+"/ownership-invite", map[string]string{"email": "late-heir@test.local"},
		apptest.Confirm("ownership_invite.create", ws.ID)))
	setAdmin(false)
	want(t, tm.h.Anon().Do("POST", root+"/join/accept", map[string]string{
		"token": founder, "name": "Late", "password": apptest.Password, "workspace_name": "Too late",
	}), 410, "invite_invalid")
	want(t, tm.h.Anon().Do("POST", root+"/join/accept", map[string]string{"token": heir, "name": "Heir", "password": apptest.Password}), 410, "invite_invalid")
}

func TestS6_ADM_1_NonMemberAdminCannotManageMembers(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := root + "/w/" + s.W.Slug
	obs := h.Read(t, "SELECT id FROM users WHERE email = 'obs@test.local'")[0]["id"].(string)
	link(t, s.Dev.Do("POST", base+"/invites", map[string]string{"email": "x@test.local", "role": "observer"}, apptest.Confirm("invite.create", s.W.ID)))
	id := h.Read(t, "SELECT id FROM invites WHERE email = 'x@test.local'")[0]["id"].(string)
	for _, r := range []*apptest.Response{
		s.Adm.Do("GET", base+"/invites", nil),
		s.Adm.Do("POST", base+"/invites", map[string]string{"email": "y@test.local", "role": "developer"}, apptest.Confirm("invite.create", s.W.ID)),
		s.Adm.Do("DELETE", base+"/invites/"+id, nil),
		s.Adm.Do("PATCH", base+"/members/"+obs, map[string]string{"role": "developer"}, apptest.Confirm("member.update", s.W.ID+":"+obs)),
		s.Adm.Do("DELETE", base+"/members/"+obs, nil, apptest.Confirm("member.remove", s.W.ID+":"+obs)),
	} {
		want(t, r, 403, "not_member")
	}
}

func TestS6_ADM_2_AddMeActsWithTheMembership(t *testing.T) {
	tm := newTeam(t)
	obs := tm.user("obs@test.local")
	want(t, tm.s.Adm.Do("POST", tm.base+"/members/self", map[string]string{"role": "observer"}, apptest.Confirm("member.self", tm.s.W.ID)), 200, "")
	if n := tm.notices("workspace_admin_joined", tm.s.W.ID); n != 1 {
		t.Fatalf("admin joined notices = %d", n)
	}
	want(t, tm.s.Adm.Do("PATCH", tm.base+"/members/"+obs, map[string]string{"role": "developer"}, apptest.Confirm("member.update", tm.s.W.ID+":"+obs)), 403, "forbidden")
}

func TestS6_ADM_3_AdminTransfersOwnership(t *testing.T) {
	tm := newTeam(t)
	if n := tm.notices("workspace_owner_changed", tm.s.W.ID); n != 1 {
		t.Fatalf("owner changed notices after the fixture transfer = %d", n)
	}
	transfer := func(target string) *apptest.Response {
		return tm.s.Adm.Do("POST", root+"/workspaces/"+tm.s.W.ID+"/owner", map[string]string{"user_id": target}, apptest.Confirm("workspace.owner", tm.s.W.ID))
	}
	want(t, transfer(tm.user("other@test.local")), 404, "not_found")
	want(t, tm.s.Adm.Do("POST", tm.base+"/members/self", map[string]string{"role": "observer"}, apptest.Confirm("member.self", tm.s.W.ID)), 200, "")
	want(t, transfer(tm.user(apptest.AdminEmail)), 403, "target_admin")
	want(t, transfer(tm.user("obs@test.local")), 200, "")
	if n := tm.notices("workspace_owner_changed", tm.s.W.ID); n != 2 {
		t.Fatalf("owner changed notices = %d", n)
	}
	// Suspending keeps the notice mandatory.
	want(t, tm.s.Adm.Do("POST", root+"/workspaces/"+tm.s.W.ID+"/suspend", nil, apptest.Confirm("workspace.suspend", tm.s.W.ID)), 200, "")
	want(t, transfer(tm.user("dev@test.local")), 200, "")
	if n := tm.notices("workspace_owner_changed", tm.s.W.ID); n != 3 {
		t.Fatalf("owner changed notices in a suspended workspace = %d", n)
	}
}

func TestS6_ADM_4_OwnershipInvite(t *testing.T) {
	tm := newTeam(t)
	invite := func(wsID, email string) *apptest.Response {
		return tm.s.Adm.Do("POST", root+"/workspaces/"+wsID+"/ownership-invite", map[string]string{"email": email}, apptest.Confirm("ownership_invite.create", wsID))
	}
	want(t, invite(tm.s.W.ID, "heir@test.local"), 409, "workspace_has_members")
	r := tm.s.Adm.Do("POST", root+"/workspaces", map[string]string{"name": "Solo", "slug": "solo"})
	want(t, r, 201, "")
	var ws struct{ ID string }
	r.Decode(&ws)
	want(t, invite(ws.ID, apptest.AdminEmail), 403, "target_admin")
	token := link(t, invite(ws.ID, "heir@test.local"))
	if n := tm.notices("workspace_owner_changed", ws.ID); n != 1 {
		t.Fatalf("notices after create = %d", n)
	}
	var view struct{ Kind string }
	tm.h.Anon().Do("POST", root+"/join/view", map[string]string{"token": token}).Decode(&view)
	if view.Kind != "ownership" {
		t.Fatalf("view kind = %q", view.Kind)
	}
	want(t, tm.h.Anon().Do("POST", root+"/join/accept", map[string]string{"token": token, "name": "Heir", "password": apptest.Password}), 201, "")
	rows := tm.h.Read(t, `SELECT u.email, m.role FROM workspace_members m JOIN users u ON u.id = m.user_id WHERE m.workspace_id = ? ORDER BY u.email`, ws.ID)
	if len(rows) != 2 || rows[0]["email"] != apptest.AdminEmail || rows[0]["role"] != "developer" || rows[1]["role"] != "owner" {
		t.Fatalf("members after accept = %v", rows)
	}
	if n := tm.notices("workspace_owner_changed", ws.ID); n != 2 {
		t.Fatalf("notices after accept = %d", n)
	}
}

func TestS6_ADM_5_DisablingAnOwnerNotifies(t *testing.T) {
	tm := newTeam(t)
	owner := tm.user("dev@test.local")
	want(t, tm.s.Adm.Do("PATCH", root+"/users/"+owner, map[string]bool{"disabled": true}, apptest.Confirm("user.status", owner)), 200, "")
	if n := tm.notices("workspace_owner_changed", tm.s.W.ID); n != 2 {
		t.Fatalf("owner changed notices = %d", n)
	}
}

func TestS6_ADM_5_RepeatedDisableChangesNothing(t *testing.T) {
	tm := newTeam(t)
	owner := tm.user("dev@test.local")
	for range 2 {
		want(t, tm.s.Adm.Do("PATCH", root+"/users/"+owner, map[string]bool{"disabled": true}, apptest.Confirm("user.status", owner)), 200, "")
	}
	if n := tm.notices("workspace_owner_changed", tm.s.W.ID); n != 2 {
		t.Fatalf("owner changed notices = %d", n)
	}
	if rows := tm.h.Read(t, "SELECT id FROM audit_log WHERE action = 'user.disable' AND target_id = ?", owner); len(rows) != 1 {
		t.Fatalf("disable audit rows = %d", len(rows))
	}
}

func TestS0_MEM_6_RemovalDisablesTheMembersChannels(t *testing.T) {
	tm := newTeam(t)
	lim, id := tm.join("lim@test.local", []string{workspaces.PermAlertsManage})
	remover, _ := tm.join("remover@test.local", []string{workspaces.PermMembersRemove})
	add := func(c *apptest.Client, name string, enabled bool) string {
		t.Helper()
		res := c.Do("POST", tm.base+"/channels", map[string]any{
			"name": name, "type": "telegram", "enabled": enabled,
			"config": map[string]any{"bot_token": "123456:canary-abcdefghijklmnopqrstuvwxyz9876", "chat_id": 42},
		})
		want(t, res, 201, "")
		var v struct {
			ID        string
			CreatedBy string `json:"created_by"`
		}
		res.Decode(&v)
		if v.CreatedBy == "" {
			t.Fatalf("channel %s has no author: %s", name, res.Body())
		}
		return v.ID
	}
	theirs, off, ours := add(lim, "Theirs", true), add(lim, "Off", false), add(tm.s.Dev, "Ours", true)
	enabled := func(id string) bool {
		return tm.h.Read(t, "SELECT enabled FROM notification_channels WHERE id = ?", id)[0]["enabled"].(int64) == 1
	}
	path, confirm := tm.base+"/members/"+id, apptest.Confirm("member.remove", tm.s.W.ID+":"+id)

	// Turning channels off needs the right to manage them, not only the right to remove members.
	want(t, remover.Do("DELETE", path+"?disable_channels=true", nil, confirm), 403, "forbidden")
	want(t, tm.s.Dev.Do("DELETE", path+"?disable_channels=true", nil, confirm), 204, "")
	if enabled(theirs) || !enabled(ours) {
		t.Fatalf("enabled: theirs %v, ours %v", enabled(theirs), enabled(ours))
	}
	rows := tm.h.Read(t, "SELECT target_id, meta FROM audit_log WHERE action = 'channel.update'")
	if len(rows) != 1 || rows[0]["target_id"] != theirs || rows[0]["meta"] != `{"fields":["enabled"]}` {
		t.Fatalf("audit = %v; %s was already off", rows, off)
	}

	// A second removal finds no member and leaves a channel turned on again alone.
	want(t, tm.s.Dev.Do("PATCH", tm.base+"/channels/"+theirs, map[string]any{"enabled": true}), 200, "")
	want(t, tm.s.Dev.Do("DELETE", path+"?disable_channels=true", nil, confirm), 404, "not_found")
	if !enabled(theirs) {
		t.Fatal("a repeated removal turned the channel off")
	}

	// Without the parameter the channels stay as they are.
	other, otherID := tm.join("other-member@test.local", []string{workspaces.PermAlertsManage})
	kept := add(other, "Kept", true)
	want(t, tm.s.Dev.Do("DELETE", tm.base+"/members/"+otherID, nil, apptest.Confirm("member.remove", tm.s.W.ID+":"+otherID)), 204, "")
	if !enabled(kept) {
		t.Fatal("a plain removal turned a channel off")
	}
}
