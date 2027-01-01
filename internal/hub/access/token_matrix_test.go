package access_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// apiToken stores a token of dev@test.local for the fixture's workspace and returns the option that sends it.
func apiToken(t *testing.T, h *apptest.Hub, ws, name string, keys []string, mayDelete bool) apptest.ReqOption {
	t.Helper()
	secret, hash := auth.NewToken(auth.APITokenPrefix)
	permissions, err := json.Marshal(keys)
	if err != nil {
		t.Fatal(err)
	}
	h.Exec(t, `INSERT INTO api_tokens (id, workspace_id, user_id, name, token_hash, permissions, can_delete, created_ms)
		SELECT ?, ?, id, ?, ?, ?, ?, 0 FROM users WHERE email = 'dev@test.local'`, "tok-"+name, ws, name, hash[:], string(permissions), mayDelete)
	return apptest.Header("Authorization", "Bearer "+secret)
}

// recordedShapes collects what the open routes decode and answer.
type recordedShapes struct {
	mu   sync.Mutex
	docs map[string]httpx.RouteInfo
	in   map[string]reflect.Type
	out  map[string]reflect.Type
}

func (s *recordedShapes) record(pattern string, in bool, t reflect.Type) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in {
		s.in[pattern] = t
	} else {
		s.out[pattern] = t
	}
}

// TestS26_ACC_2_S26_ACC_4_S26_ACC_5_S26_DOC_1_OpenRoutes calls every open route with tokens of a developer and
// compares the API reference with what the routes decode and return.
func TestS26_ACC_2_S26_ACC_4_S26_ACC_5_S26_DOC_1_OpenRoutes(t *testing.T) {
	probes := new(matrixProbes)
	_ = apptest.New(t, apptest.WithModules(probes))
	shapes := &recordedShapes{docs: map[string]httpx.RouteInfo{}, in: map[string]reflect.Type{}, out: map[string]reflect.Type{}}
	for _, route := range probes.router.Routes() {
		if route.Doc != nil {
			shapes.docs[route.Pattern] = route
		}
	}
	t.Run("routes", func(t *testing.T) {
		for _, row := range matrix {
			if _, open := shapes.docs[row.pattern]; !open {
				continue
			}
			t.Run(row.pattern, func(t *testing.T) {
				t.Parallel()
				f := newMatrixFixture(t, row.pattern)
				f.seedServer(row)
				f.router.RecordShapes(shapes.record)
				full := apiToken(t, f.h, f.seed.W.ID, "full", workspaces.TokenPermissions, true)
				reader := apiToken(t, f.h, f.seed.W.ID, "reader", []string{}, true)
				keeper := apiToken(t, f.h, f.seed.W.ID, "keeper", workspaces.TokenPermissions, false)
				req := f.request(row, 3)
				if req.method != http.MethodGet {
					f.want(f.call(f.h.Anon(), req, reader), 403, "forbidden")
				}
				if req.method == http.MethodDelete {
					f.want(f.call(f.h.Anon(), req, keeper), 403, "token_delete")
				}
				f.want(f.call(f.h.Anon(), req, full), row.expect[3], "")
				if fields := shapes.docs[row.pattern].Doc.Fields; fields != nil {
					// The route knows every field the reference names and refuses others with bad_request.
					body := map[string]any{}
					for _, name := range fields() {
						body[name] = map[string]any{}
					}
					req = f.request(row, 3)
					req.body = body
					refusal := "validation"
					if strings.Contains(row.pattern, "/servers/") || strings.Contains(row.pattern, "/backups/") {
						refusal = "bad_request" // These two answer a wrong type and an unknown field alike.
					}
					f.want(f.call(f.h.Anon(), req, full), 400, refusal)
					// A wrong rid is refused before the other names are looked at.
					delete(body, "rid")
					body["no_such_field"] = true
					f.want(f.call(f.h.Anon(), req, full), 400, "bad_request")
				}
			})
		}
	})
	if !t.Failed() {
		compareReference(t, shapes)
	}
}

func TestS26_ACC_1_S26_ACC_2_S26_ACC_3_S26_ACC_6_ClosedRoutes(t *testing.T) {
	probes := new(matrixProbes)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(probes))
	s := h.Seed()
	token := apiToken(t, h, s.W.ID, "full", workspaces.TokenPermissions, true)
	for _, route := range probes.router.Routes() {
		if route.Doc != nil || route.TokenOnly || route.Policy == "Public" || strings.HasPrefix(route.Policy, "Machine(") {
			continue
		}
		method, path, _ := strings.Cut(route.Pattern, " ")
		path = strings.NewReplacer("{ws}", s.W.Slug, "{id}", "x", "{userId}", "x").Replace(path)
		if r := h.Anon().Do(method, path, nil, token); r.Status() != 403 || r.Code() != "token_not_allowed" {
			t.Errorf("%s with a token: %d %s", route.Pattern, r.Status(), r.Code())
		}
	}
	// The routes above used up the requests a token has in a minute (S26-ACC-7).
	token = apiToken(t, h, s.W.ID, "second", workspaces.TokenPermissions, true)
	sites := func(ws string) string { return matrixAPI + "/w/" + ws + "/sites" }
	check := func(name string, r *apptest.Response, status int, code string) {
		t.Helper()
		if r.Status() != status || r.Code() != code {
			t.Errorf("%s: got %d %s, want %d %s", name, r.Status(), r.Code(), status, code)
		}
	}
	check("no such token", h.Anon().Do("GET", sites(s.W.Slug), nil, apptest.Header("Authorization", "Bearer wtp_"+strings.Repeat("A", 43))), 401, "unauthenticated")
	// The cookie of an admin sent along gives the token nothing.
	check("a cookie next to a token", s.Adm.Do("GET", matrixAPI+"/users", nil, token), 403, "token_not_allowed")
	h.Exec(t, "INSERT INTO workspaces (id, name, slug, status, created, updated) VALUES ('w-second', 'Second', 'second', 'active', 0, 0)")
	h.Exec(t, `INSERT INTO workspace_members (workspace_id, user_id, role, created, updated)
		SELECT 'w-second', id, 'owner', 0, 0 FROM users WHERE email = 'dev@test.local'`)
	check("another workspace of the member", h.Anon().Do("GET", sites("second"), nil, token), 404, "not_found")
	check("the token's workspace", h.Anon().Do("GET", sites(s.W.Slug), nil, token), 200, "")
	h.Exec(t, "UPDATE workspaces SET totp_required = 1 WHERE id = ?", s.W.ID)
	check("two-factor sign-in required", h.Anon().Do("GET", sites(s.W.Slug), nil, token), 403, "totp_required")
	h.Exec(t, "UPDATE workspaces SET totp_required = 0 WHERE id = ?", s.W.ID)
	h.Exec(t, "UPDATE api_tokens SET expires_ms = ?", h.Clock().Now().UnixMilli())
	check("an expired token", h.Anon().Do("GET", sites(s.W.Slug), nil, token), 401, "unauthenticated")
}

// Bulk routes delete by a POST, which the router does not see as a deletion.
func TestS26_ACC_5_BulkDeleteNeedsTheSwitch(t *testing.T) {
	probes := new(matrixProbes)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(probes))
	s := h.Seed()
	keeper := apiToken(t, h, s.W.ID, "keeper", workspaces.TokenPermissions, false)
	full := apiToken(t, h, s.W.ID, "full", workspaces.TokenPermissions, true)
	body := map[string]any{"ids": []string{"unknown"}, "action": "delete"}
	tested := 0
	for _, route := range probes.router.Routes() {
		method, path, _ := strings.Cut(route.Pattern, " ")
		if route.Doc == nil || !strings.HasSuffix(path, "/bulk") {
			continue
		}
		path = strings.Replace(path, "{ws}", s.W.Slug, 1)
		if r := h.Anon().Do(method, path, body, full); r.Code() == "bad_request" {
			continue // Deleting is not among the actions of this route.
		}
		tested++
		if r := h.Anon().Do(method, path, body, keeper); r.Status() != 403 || r.Code() != "token_delete" {
			t.Errorf("%s: %d %s, want 403 token_delete", route.Pattern, r.Status(), r.Code())
		}
	}
	if tested < 2 {
		t.Fatalf("%d bulk routes delete", tested)
	}
}

// What a token or its owner lost after the request was let in is refused inside the write.
func TestS26_ACC_3_RecheckInsideWrite(t *testing.T) {
	probes := new(matrixProbes)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(probes))
	s := h.Seed()
	service, d := probes.app.Access, probes.app.DB
	for name, tc := range map[string]struct {
		lose   string
		status int
	}{
		"nothing lost":     {"UPDATE users SET name = name", 204},
		"token revoked":    {"DELETE FROM api_tokens", 401},
		"token expired":    {"UPDATE api_tokens SET expires_ms = 1", 401},
		"account disabled": {"UPDATE users SET disabled = 1", 401},
		"permission lost":  {"UPDATE workspace_members SET permissions = '[]'", 403},
		"member removed":   {"DELETE FROM workspace_members", 401},
		"2FA now required": {"UPDATE workspaces SET totp_required = 1", 403},
	} {
		h.Exec(t, "UPDATE users SET disabled = 0")
		h.Exec(t, "UPDATE workspaces SET totp_required = 0")
		h.Exec(t, `INSERT INTO workspace_members (workspace_id, user_id, role, permissions, created, updated)
			SELECT ?, id, 'developer', '["groups.manage"]', 0, 0 FROM users WHERE email = 'dev@test.local'
			ON CONFLICT DO UPDATE SET permissions = excluded.permissions`, s.W.ID)
		h.Exec(t, "DELETE FROM api_tokens")
		option := apiToken(t, h, s.W.ID, "racing", []string{workspaces.PermGroupsManage}, false)
		router := httpx.NewRouter(httpx.RouterDeps{
			Clock: h.Clock(), AuthenticateToken: service.AuthenticateToken, ResolveWorkspace: service.ResolveWorkspace,
		})
		router.Workspace("/w/{ws}").Handle("POST /race", access.Permitted(workspaces.PermGroupsManage), func(w http.ResponseWriter, r *http.Request) error {
			ctx := r.Context()
			if err := d.Write(ctx, func(tx *db.Tx) error {
				_, err := tx.ExecContext(ctx, tc.lose)
				return err
			}); err != nil {
				return err
			}
			err := d.Write(ctx, func(tx *db.Tx) error { return service.Require(ctx, tx, "group.manage", s.W.ID) })
			if err == nil {
				w.WriteHeader(http.StatusNoContent)
			}
			return err
		}, httpx.Open("Race"))
		req := httptest.NewRequest(http.MethodPost, "/w/"+s.W.Slug+"/race", nil)
		option(nil, req)
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != tc.status {
			t.Errorf("%s: %d %s, want %d", name, out.Code, out.Body, tc.status)
		}
	}
}

// A token shows and changes no more than its own keys allow, whatever its owner may do (S26-ACC-4 to S26-ACC-6).
func TestS26_ACC_4_S26_ACC_5_S26_ACC_6_LessThanTheOwner(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := matrixAPI + "/w/" + s.W.Slug
	keys := []string{workspaces.PermSitesManage, workspaces.PermHeartbeatsManage, workspaces.PermAlertsManage, workspaces.PermErrorsProjects}
	reader := apiToken(t, h, s.W.ID, "reader", []string{}, true)
	keeper := apiToken(t, h, s.W.ID, "keeper", keys, false)
	full := apiToken(t, h, s.W.ID, "full", keys, true)
	create := func(path string, body any) string {
		t.Helper()
		r := s.Dev.Do("POST", base+path, body)
		var out struct{ ID string }
		if r.Decode(&out); r.Status() != 201 || out.ID == "" {
			t.Fatalf("POST %s: %d %s", path, r.Status(), r.Body())
		}
		return path + "/" + out.ID
	}
	for _, tc := range []struct{ path, secret string }{
		{create("/heartbeats", map[string]string{"name": "Nightly"}), "/ping/"},
		{create("/sites", map[string]string{"url": "http://localhost/", "method": "POST", "body": "canary-body"}), "canary-body"},
		{create("/channels", map[string]any{"name": "Hook", "type": "webhook", "config": map[string]string{"url": "https://hooks.example.com/canary-path"}}), "canary-path"},
	} {
		if r := h.Anon().Do("GET", base+tc.path, nil, full); r.Status() != 200 || !r.Contains(tc.secret) {
			t.Errorf("%s with the key: %d, %s is missing in %s", tc.path, r.Status(), tc.secret, r.Body())
		}
		if r := h.Anon().Do("GET", base+tc.path, nil, reader); r.Status() != 200 || r.Contains(tc.secret) {
			t.Errorf("%s without the key: %d, shows %s", tc.path, r.Status(), tc.secret)
		}
	}
	project := base + create("/errors/projects", map[string]any{"name": "App", "retention_d": 30})
	shorter := map[string]int{"retention_d": 1}
	if r := h.Anon().Do("PATCH", project, shorter, keeper); r.Status() != 403 || r.Code() != "token_delete" {
		t.Errorf("a shorter retention without the switch: %d %s", r.Status(), r.Code())
	}
	if r := h.Anon().Do("PATCH", project, map[string]int{"retention_d": 60}, keeper); r.Status() != 200 {
		t.Errorf("a longer retention: %d %s", r.Status(), r.Code())
	}
	if r := h.Anon().Do("PATCH", project, shorter, full); r.Status() != 200 {
		t.Errorf("a shorter retention with the switch: %d %s", r.Status(), r.Code())
	}
	// The owner of the token becomes a hub admin: another workspace stays closed, a suspended one refuses writes.
	h.Exec(t, "UPDATE users SET is_admin = 1 WHERE email = 'dev@test.local'")
	if r := h.Anon().Do("GET", matrixAPI+"/w/"+s.W2.Slug+"/sites", nil, full); r.Status() != 404 {
		t.Errorf("a workspace the admin is no member of: %d %s", r.Status(), r.Code())
	}
	h.Exec(t, "UPDATE workspaces SET status = 'suspended' WHERE id = ?", s.W.ID)
	if r := h.Anon().Do("PATCH", project, map[string]string{"name": "New"}, full); r.Status() != 409 {
		t.Errorf("a write in a suspended workspace: %d %s", r.Status(), r.Code())
	}
}
