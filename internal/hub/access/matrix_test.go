package access_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type matrixProbes struct {
	router *httpx.Router
	app    *app.App
}

func (*matrixProbes) Name() string { return "matrix_probes" }
func (m *matrixProbes) Register(a *app.App, r *httpx.Router) error {
	m.router = r
	m.app = a
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /t-member", access.Member, matrixOK)
	ws.Handle("POST /t-dev", access.Developer, matrixOK)
	return nil
}
func (*matrixProbes) Start(context.Context) error           { return nil }
func (*matrixProbes) Stop(context.Context) error            { return nil }
func matrixOK(w http.ResponseWriter, _ *http.Request) error { return httpx.JSON(w, 200, struct{}{}) }

func TestS0_MEM_4_ExplicitMembershipRoutes(t *testing.T) {
	probes := new(matrixProbes)
	_ = apptest.New(t, apptest.WithModules(probes))
	want := map[string]bool{
		"GET /api/watchet/w/{ws}/members":             true,
		"PATCH /api/watchet/w/{ws}/members/{userId}":  true,
		"DELETE /api/watchet/w/{ws}/members/{userId}": true,
		"POST /api/watchet/w/{ws}/members/self":       true,
	}
	for _, route := range probes.router.Routes() {
		if !strings.Contains(route.Pattern, "/members") {
			continue
		}
		key := route.Pattern
		if !want[key] {
			t.Errorf("unexpected membership route %s", route.Pattern)
		}
		delete(want, key)
	}
	for route := range want {
		t.Errorf("missing membership route %s", route)
	}
}

const matrixAPI = "/api/watchet"

type matrixRow struct {
	pattern string
	expect  [6]int
	action  string
}

var (
	publicRow    = [6]int{200, 200, 200, 200, 200, 200}
	sessionRow   = [6]int{401, 200, 200, 200, 200, 401}
	adminRow     = [6]int{401, 403, 403, 403, 200, 401}
	memberRow    = [6]int{401, 404, 200, 200, 200, 401}
	developerRow = [6]int{401, 404, 403, 200, 200, 401}
)

var matrix = []matrixRow{
	{"GET /api/watchet/health", publicRow, ""},
	{"GET /api/watchet/setup/status", publicRow, ""},
	{"POST /api/watchet/setup", [6]int{403, 403, 403, 403, 403, 403}, ""},
	{"POST /api/watchet/auth/login", publicRow, ""},
	{"POST /api/watchet/auth/logout", [6]int{401, 204, 204, 204, 204, 401}, ""},
	{"POST /api/watchet/auth/logout-all", [6]int{401, 204, 204, 204, 204, 401}, ""},
	{"GET /api/watchet/auth/sessions", sessionRow, ""},
	{"DELETE /api/watchet/auth/sessions/{id}", [6]int{401, 204, 204, 204, 204, 401}, ""},
	{"POST /api/watchet/auth/confirm", sessionRow, ""},
	{"GET /api/watchet/me", sessionRow, ""},
	{"PATCH /api/watchet/account", sessionRow, ""},
	{"POST /api/watchet/account/password", [6]int{401, 204, 204, 204, 204, 401}, ""},
	{"GET /api/watchet/settings", adminRow, ""},
	{"PATCH /api/watchet/settings", adminRow, "settings.urls"},
	{"GET /api/watchet/workspaces", sessionRow, ""},
	{"POST /api/watchet/workspaces", [6]int{401, 403, 403, 403, 201, 401}, ""},
	{"PATCH /api/watchet/workspaces/{id}", adminRow, ""},
	{"POST /api/watchet/workspaces/{id}/suspend", adminRow, "workspace.suspend"},
	{"POST /api/watchet/workspaces/{id}/resume", adminRow, "workspace.resume"},
	{"POST /api/watchet/workspaces/{id}/delete", adminRow, "workspace.delete"},
	{"POST /api/watchet/workspaces/{id}/restore", adminRow, "workspace.restore"},
	{"GET /api/watchet/w/{ws}/members", memberRow, ""},
	{"PATCH /api/watchet/w/{ws}/members/{userId}", developerRow, "member.update"},
	{"DELETE /api/watchet/w/{ws}/members/{userId}", [6]int{401, 404, 403, 204, 204, 401}, "member.remove"},
	{"POST /api/watchet/w/{ws}/members/self", [6]int{401, 404, 403, 403, 200, 401}, "member.self"},
	{"GET /api/watchet/w/{ws}/invites", developerRow, ""},
	{"POST /api/watchet/w/{ws}/invites", [6]int{401, 404, 403, 201, 201, 401}, "invite.create"},
	{"DELETE /api/watchet/w/{ws}/invites/{id}", [6]int{401, 404, 403, 204, 204, 401}, ""},
	{"GET /api/watchet/invites", adminRow, ""},
	{"POST /api/watchet/invites", [6]int{401, 403, 403, 403, 201, 401}, "hub_invite.create"},
	{"DELETE /api/watchet/invites/{id}", [6]int{401, 403, 403, 403, 204, 401}, ""},
	{"POST /api/watchet/join/view", [6]int{200, 0, 0, 0, 0, 200}, ""},
	{"POST /api/watchet/join/accept", [6]int{201, 0, 0, 0, 0, 201}, ""},
	{"GET /api/watchet/w/{ws}/audit", memberRow, ""},
	{"GET /api/watchet/audit", adminRow, ""},
	{"GET /api/watchet/users", adminRow, ""},
	{"PATCH /api/watchet/users/{id}", adminRow, "user.status"},
	{"GET /api/watchet/self-backups", adminRow, ""},
	{"POST /api/watchet/self-backups", [6]int{401, 403, 403, 403, 201, 401}, ""},
	{"GET /api/watchet/system", adminRow, ""},
	{"GET /api/watchet/self/metrics", [6]int{401, 401, 401, 401, 401, 200}, ""},
	{"GET /dl/agent/{arch}", [6]int{404, 404, 404, 404, 404, 404}, ""},
	{"GET /{path...}", publicRow, ""},
	{"GET /api/watchet/w/{ws}/t-member", [6]int{401, 404, 200, 200, 403, 401}, ""},
	{"POST /api/watchet/w/{ws}/t-dev", [6]int{401, 404, 403, 200, 403, 401}, ""},
}

func TestS0_HTTP_2_CompleteRouteInventory(t *testing.T) {
	probes := new(matrixProbes)
	apptest.New(t, apptest.WithModules(probes))
	rows := make(map[string]bool, len(matrix))
	for _, row := range matrix {
		if rows[row.pattern] {
			t.Errorf("duplicate matrix route %s", row.pattern)
		}
		rows[row.pattern] = true
	}
	for _, route := range probes.router.Routes() {
		if !rows[route.Pattern] {
			t.Errorf("registered route has no matrix row: %s", route.Pattern)
		}
		delete(rows, route.Pattern)
	}
	for route := range rows {
		t.Errorf("matrix row has no registered route: %s", route)
	}
}

type matrixFixture struct {
	t       *testing.T
	h       *apptest.Hub
	seed    apptest.Seed
	clients []*apptest.Client
}

func newMatrixFixture(t *testing.T) matrixFixture {
	h := apptest.New(t, apptest.WithSetup(), apptest.WithModules(new(matrixProbes)), apptest.WithEnv(map[string]string{
		"WATCHET_MIN_FREE_MB": "0",
		"WATCHET_PUBLIC_URL":  "",
	}))
	s := h.Seed()
	return matrixFixture{t, h, s, []*apptest.Client{h.Anon(), s.Other, s.Obs, s.Dev, s.Adm, s.Mach}}
}

func (f matrixFixture) transition(action string) {
	f.t.Helper()
	w := f.seed.W.ID
	f.want(f.seed.Adm.Do("POST", matrixAPI+"/workspaces/"+w+"/"+action, nil, apptest.Confirm("workspace."+action, w)), 200, "")
}

func (f matrixFixture) want(r *apptest.Response, status int, code string) {
	f.t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		f.t.Fatalf("got %d %s, want %d %s", r.Status(), r.Code(), status, code)
	}
}

func (f matrixFixture) user(email string) string {
	f.t.Helper()
	return f.h.Read(f.t, "SELECT id FROM users WHERE email = ?", email)[0]["id"].(string)
}

func (f matrixFixture) invite(scope string, actor int) (id, token string) {
	f.t.Helper()
	body := map[string]string{"email": fmt.Sprintf("invited%d@test.local", actor)}
	action, target := "hub_invite.create", "hub"
	if scope != "" {
		body["role"] = "observer"
		action, target = "invite.create", f.seed.W.ID
	}
	r := f.seed.Adm.Do("POST", matrixAPI+scope+"/invites", body, apptest.Confirm(action, target))
	f.want(r, 201, "")
	var invite struct {
		Invite struct{ ID string }
		Link   string
	}
	r.Decode(&invite)
	_, token, _ = strings.Cut(invite.Link, "#")
	return invite.Invite.ID, token
}

type matrixRequest struct {
	method, path, target string
	body                 any
}

func (f matrixFixture) request(row matrixRow, actor int) matrixRequest {
	f.t.Helper()
	method, path, _ := strings.Cut(row.pattern, " ")
	w := f.seed.W
	scope := "/w/" + w.Slug
	userID := f.user("obs@test.local")
	email := "test-" + strconv.Itoa(actor) + "@test.local"
	id, target := w.ID, w.ID
	var body any
	switch row.pattern {
	case "POST /api/watchet/setup":
		body = map[string]string{
			"code": "ABCD-EFGH-JKMN", "email": email, "password": apptest.Password,
			"name": "Already set up", "lang": "en", "tz": "UTC", "workspace_name": "Test", "workspace_slug": "test",
		}
	case "POST /api/watchet/auth/login":
		body = map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}
	case "DELETE /api/watchet/auth/sessions/{id}":
		if actor >= 1 && actor <= 4 {
			var me struct{ Session struct{ ID string } }
			f.clients[actor].Do("GET", matrixAPI+"/me", nil).Decode(&me)
			id = me.Session.ID
		}
	case "POST /api/watchet/auth/confirm":
		body = map[string]string{"password": apptest.Password, "action": "workspace.suspend", "target": w.ID}
	case "PATCH /api/watchet/account":
		body = map[string]string{"name": "Updated Name"}
	case "POST /api/watchet/account/password":
		body = map[string]string{"current": apptest.Password, "new": "changed fixture password"}
	case "PATCH /api/watchet/settings":
		body, target = map[string]string{"machine_url": "https://machine.test.local"}, "global"
	case "POST /api/watchet/workspaces":
		body = map[string]string{"name": "New Workspace", "slug": "new-workspace"}
	case "PATCH /api/watchet/workspaces/{id}":
		body = map[string]string{"name": "Renamed Workspace"}
	case "PATCH /api/watchet/w/{ws}/members/{userId}":
		body, target = map[string]string{"role": "developer"}, w.ID+":"+userID
	case "DELETE /api/watchet/w/{ws}/members/{userId}":
		// The developer removes the observer. The administrator then removes the developer.
		if actor == 4 && row.expect[3] == 204 {
			userID = f.user("dev@test.local")
		}
		target = w.ID + ":" + userID
	case "POST /api/watchet/w/{ws}/members/self":
		body = map[string]string{"role": "developer"}
	case "POST /api/watchet/w/{ws}/invites":
		body = map[string]string{"role": "observer", "email": email}
	case "POST /api/watchet/invites":
		body, target = map[string]string{"email": email}, "hub"
	case "DELETE /api/watchet/w/{ws}/invites/{id}":
		id, _ = f.invite(scope, actor)
	case "DELETE /api/watchet/invites/{id}":
		id, _ = f.invite("", actor)
	case "POST /api/watchet/join/view":
		_, token := f.invite(scope, actor)
		body = map[string]string{"token": token}
	case "POST /api/watchet/join/accept":
		_, token := f.invite(scope, actor)
		body = map[string]string{"token": token, "password": apptest.Password, "name": "Invited", "lang": "en", "tz": "UTC"}
	case "PATCH /api/watchet/users/{id}":
		body, id, target = map[string]bool{"disabled": true}, userID, userID
		if row.action == "user.admin" {
			body = map[string]bool{"is_admin": true}
		}
	}
	path = strings.NewReplacer("{id}", id, "{ws}", w.Slug, "{userId}", userID, "{arch}", "arm64", "{path...}", "").Replace(path)
	return matrixRequest{method, path, target, body}
}

func TestS0_MAT_1_ActiveMatrix(t *testing.T) {
	for _, row := range matrix {
		t.Run(row.pattern, func(t *testing.T) {
			f := newMatrixFixture(t)
			switch row.action {
			case "workspace.resume":
				f.transition("suspend")
			case "workspace.restore":
				f.transition("delete")
			}
			f.exercise(row, "")
		})
	}
}

func (f matrixFixture) exercise(row matrixRow, state string) {
	f.t.Helper()
	names := []string{"anon", "other", "obs", "dev", "adm", "mach"}
	for actor, client := range f.clients {
		want := row.expect[actor]
		if want == 0 {
			continue
		}
		f.t.Run(names[actor], func(t *testing.T) {
			req := f.request(row, actor)
			var code string
			switch {
			case state == "deleted" && (actor == 2 || actor == 3):
				want, code = 404, "not_found"
			case state == "deleted" && actor == 4 && req.method != "GET" && want < 300:
				want, code = 409, "workspace_deleted"
			case state == "suspended" && actor == 3 && req.method != "GET" && want < 300:
				want, code = 409, "workspace_suspended"
			}
			var opts []apptest.ReqOption
			if row.action != "" && actor >= 1 && actor <= 4 {
				opts = append(opts, apptest.Confirm(row.action, req.target))
			}
			got := client.Do(req.method, req.path, req.body, opts...)
			if got.Status() != want || code != "" && got.Code() != code {
				t.Fatalf("got %d %s, want %d %s", got.Status(), got.Code(), want, code)
			}
		})
	}
}

func TestS0_MAT_2_SuspendedMatrix(t *testing.T) { workspaceStateMatrix(t, "suspend", "suspended") }

func TestS0_MAT_3_DeletedMatrix(t *testing.T) { workspaceStateMatrix(t, "delete", "deleted") }

func workspaceStateMatrix(t *testing.T, action, state string) {
	for _, row := range matrix {
		if !strings.Contains(row.pattern, "{ws}") {
			continue
		}
		t.Run(row.pattern, func(t *testing.T) {
			f := newMatrixFixture(t)
			// Supply open invite targets before the workspace changes state.
			if row.pattern == "DELETE /api/watchet/w/{ws}/invites/{id}" {
				f.workspaceInviteMatrix(row, action, state)
				return
			}
			f.transition(action)
			f.exercise(row, state)
		})
	}
}

func (f matrixFixture) workspaceInviteMatrix(row matrixRow, action, state string) {
	f.t.Helper()
	path := matrixAPI + "/w/" + f.seed.W.Slug + "/invites/"
	var ids [6]string
	for actor := range ids {
		ids[actor], _ = f.invite("/w/"+f.seed.W.Slug, actor)
	}
	f.transition(action)
	for actor, client := range f.clients {
		want, code := row.expect[actor], ""
		if state == "deleted" && (actor == 2 || actor == 3) {
			want, code = 404, "not_found"
		}
		if state == "deleted" && actor == 4 || state == "suspended" && actor == 3 {
			want, code = 409, "workspace_"+state
		}
		f.want(client.Do("DELETE", path+ids[actor], nil), want, code)
	}
}

func TestS0_MAT_4_LossOfAccess(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(disabled), func(t *testing.T) {
			f := newMatrixFixture(t)
			id := f.user("dev@test.local")
			w := f.seed.W
			path := matrixAPI + "/w/" + w.Slug + "/members"
			f.want(f.seed.Dev.Do("GET", path, nil), 200, "")
			if disabled {
				f.want(f.seed.Adm.Do("PATCH", matrixAPI+"/users/"+id, map[string]bool{"disabled": true}, apptest.Confirm("user.status", id)), 200, "")
				f.want(f.seed.Dev.Do("GET", path, nil), 401, "unauthenticated")
				return
			}
			f.want(f.seed.Adm.Do("DELETE", path+"/"+id, nil, apptest.Confirm("member.remove", w.ID+":"+id)), 204, "")
			f.want(f.seed.Dev.Do("GET", path, nil), 404, "not_found")
		})
	}
}

func TestS0_MAT_5_ConfirmationMatrix(t *testing.T) {
	rows := append([]matrixRow(nil), matrix...)
	rows = append(rows, matrixRow{"PATCH /api/watchet/users/{id}", adminRow, "user.admin"})
	for _, row := range rows {
		if row.action == "" {
			continue
		}
		t.Run(row.action, func(t *testing.T) {
			f := newMatrixFixture(t)
			switch row.action {
			case "workspace.resume":
				f.transition("suspend")
			case "workspace.restore":
				f.transition("delete")
			}
			req := f.request(row, 4)
			send := func(token string) *apptest.Response {
				return f.seed.Adm.Do(req.method, req.path, req.body, apptest.Header("X-Watchet-Confirm", token))
			}
			issue := func(client *apptest.Client, action, target string) string {
				var body struct {
					Token string `json:"confirm_token"`
				}
				r := client.Do("POST", matrixAPI+"/auth/confirm", map[string]string{
					"password": apptest.Password, "action": action, "target": target,
				})
				f.want(r, 200, "")
				r.Decode(&body)
				return body.Token
			}
			f.want(send(""), 403, "confirm_required")
			other := "workspace.suspend"
			if row.action == other {
				other = "workspace.delete"
			}
			f.want(send(issue(f.seed.Adm, other, req.target)), 403, "confirm_invalid")
			f.want(send(issue(f.seed.Adm, row.action, f.seed.W2.ID+":different")), 403, "confirm_invalid")
			second := f.h.Login(apptest.AdminEmail, apptest.Password)
			f.want(send(issue(second, row.action, req.target)), 403, "confirm_invalid")
			expired := issue(f.seed.Adm, row.action, req.target)
			f.h.Clock().Advance(5*time.Minute + time.Millisecond)
			f.want(send(expired), 403, "confirm_invalid")
			valid := issue(f.seed.Adm, row.action, req.target)
			f.want(send(valid), row.expect[4], "")
			if row.action == "settings.urls" {
				req.body = map[string]string{"machine_url": "https://another-machine.test.local"}
			}
			f.want(send(valid), 403, "confirm_invalid")
		})
	}
}
