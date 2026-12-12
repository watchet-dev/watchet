package access_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func TestS0_ACC_1_S0_HTTP_19_S0_RED_5_S0_RED_6_TransactionalAccess(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(100, 0))
	dir := t.TempDir()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: f})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	if _, err := d.Migrate(t.Context(), dir, "test"); err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(t.Context(), d, f, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := access.New(d, a)
	s.Freeze()
	var token string
	var session auth.Session
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		ctx := tx.Context()
		if err := users.Create(ctx, tx, users.NewUser{ID: "user", Email: "user@test.local", Name: "User", Lang: "en", TZ: "UTC", PasswordHash: "$argon2id$fixture"}); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, "workspace", "Original", "ws"); err != nil {
			return err
		}
		if err := workspaces.AddMember(ctx, tx, "workspace", "user", "developer"); err != nil {
			return err
		}
		var err error
		session, token, err = a.NewSession(ctx, tx, "user", netip.Addr{}, "")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r := httpx.NewRouter(httpx.RouterDeps{
		Clock: f,
		Authenticate: func(r *http.Request) (*http.Request, httpx.Identity, error) {
			return s.Authenticate(r, false)
		},
		ResolveWorkspace: s.ResolveWorkspace,
	})
	workspace := r.Workspace("/api/watchet/w/{ws}")
	type nameBody struct {
		Name string `json:"name"`
	}
	canary, _ := auth.NewToken("wts_")
	testOnlyFailure := errors.New("fixture failure " + canary)
	workspace.Handle("POST /mutate", access.Developer, func(_ http.ResponseWriter, r *http.Request) error {
		resolved, role, ok := access.WorkspaceFrom(r.Context())
		if !ok || resolved.ID != "workspace" || role != "developer" {
			return errors.New("workspace context missing")
		}
		ctx := r.Context()
		return d.Write(ctx, func(tx *db.Tx) error {
			if err := s.Require(ctx, tx, "invite.revoke", "workspace"); err != nil {
				return err
			}
			if err := workspaces.Rename(ctx, tx, "workspace", "Changed"); err != nil {
				return err
			}
			id := "workspace"
			entry := access.Entry{
				Action: "workspace.rename", WorkspaceID: &id, TargetType: "workspace", TargetID: id,
				Meta: nameBody{Name: canary},
			}
			if err := access.Audit(ctx, tx, entry); err != nil {
				return err
			}
			if r.Header.Get("X-Fail") != "" {
				return testOnlyFailure
			}
			return nil
		})
	})
	workspace.Handle("POST /confirm", access.Developer, func(_ http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		return d.Write(ctx, func(tx *db.Tx) error {
			if err := s.RequireConfirm(ctx, tx, "invite.create", "workspace"); err != nil {
				return err
			}
			return testOnlyFailure
		})
	})
	workspace.Handle("POST /membership-race", access.Developer, func(_ http.ResponseWriter, r *http.Request) error {
		if err := d.Write(r.Context(), func(tx *db.Tx) error {
			return workspaces.RemoveMember(tx.Context(), tx, "workspace", "user")
		}); err != nil {
			return err
		}
		ctx := r.Context()
		return d.Write(ctx, func(tx *db.Tx) error {
			if err := s.Require(ctx, tx, "invite.revoke", "workspace"); err != nil {
				return err
			}
			return workspaces.Rename(ctx, tx, "workspace", "Unauthorized")
		})
	})
	call := func(path string, fail bool, confirm ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/watchet/w/ws/"+path, nil)
		cookie := httptest.NewRecorder()
		auth.WriteCookie(cookie, false, token, time.Hour)
		req.AddCookie(cookie.Result().Cookies()[0])
		if fail {
			req.Header.Set("X-Fail", "yes")
		}
		if len(confirm) != 0 {
			req.Header.Set("X-Watchet-Confirm", confirm[0])
		}
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		return out
	}
	failed := call("mutate", true)
	if failed.Code != 500 || strings.Contains(failed.Body.String(), canary) {
		t.Fatal("internal error envelope exposes handler error")
	}
	w, err := workspaces.ByID(t.Context(), d.Reader(), "workspace")
	if err != nil || w.Name != "Original" {
		t.Fatal("failed handler changed workspace")
	}
	if _, err := access.WorkspaceAuditByID(t.Context(), d.Reader(), "workspace", 1); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("failed handler left audit row")
	}
	if out := call("mutate", false); out.Code != 200 {
		t.Fatalf("mutation: %d", out.Code)
	}
	entry, err := access.WorkspaceAuditByID(t.Context(), d.Reader(), "workspace", 1)
	if err != nil || entry.Actor != "user" || entry.Meta != `{"name":"wts_***"}` {
		t.Fatal("typed audit metadata was not redacted")
	}
	confirm, _ := a.IssueConfirm(auth.Confirmation{SessionID: session.ID, UserID: session.UserID, Action: "invite.create", Target: "workspace"})
	if out := call("confirm", false); out.Code != 403 || !strings.Contains(out.Body.String(), "confirm_required") {
		t.Fatal("missing confirmation was accepted")
	}
	if out := call("confirm", false, confirm); out.Code != 500 {
		t.Fatal("valid confirmation did not reach rollback fixture")
	}
	if out := call("confirm", false, confirm); out.Code != 403 || !strings.Contains(out.Body.String(), "confirm_invalid") {
		t.Fatal("confirmation escaped rollback")
	}
	if out := call("membership-race", false); out.Code != 404 {
		t.Fatalf("membership race: %d", out.Code)
	}
	w, err = workspaces.ByID(t.Context(), d.Reader(), "workspace")
	if err != nil || w.Name != "Changed" {
		t.Fatal("membership race changed workspace")
	}
}

func TestS0_ACC_2_ActionRegistration(t *testing.T) {
	t.Parallel()
	s := access.New(nil, nil)
	for _, action := range []access.Action{
		{Name: "workspace.create", Policy: access.Admin, Write: true},
		{Name: "test.invalid", Workspace: true, Policy: access.Session},
	} {
		if err := s.RegisterAction(action); err == nil {
			t.Fatalf("accepted invalid registration %s", action.Name)
		}
	}
	action := access.Action{Name: "test.write", Workspace: true, Policy: access.Developer, Write: true, Confirm: true}
	if err := s.RegisterAction(action); err != nil || !s.NeedsConfirm(action.Name) {
		t.Fatalf("register extension: %v", err)
	}
	if !s.Can(access.Identity{SignedIn: true}, action.Name, access.WorkspaceAccess{Found: true, Member: true, Developer: true}) ||
		s.Can(access.Identity{SignedIn: true}, action.Name, access.WorkspaceAccess{Found: true, Member: true, Developer: true, Status: "suspended"}) {
		t.Fatal("registered action ignored role or workspace status")
	}
	if err := s.RegisterAction(action); err == nil {
		t.Fatal("accepted duplicate extension")
	}
	s.Freeze()
	action.Name = "test.late"
	if err := s.RegisterAction(action); err == nil {
		t.Fatal("accepted late registration")
	}
}

func TestS0_ACC_2_PolicyWithoutArgumentPanics(t *testing.T) {
	t.Parallel()
	for name, build := range map[string]func(){
		"machine without kind":  func() { access.Machine("") },
		"permitted without key": func() { access.Permitted("") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if recover() == nil {
					t.Fatal("built a policy without its argument")
				}
			}()
			build()
		})
	}
}

func TestMetricsAuthenticator(t *testing.T) {
	t.Parallel()
	s := access.New(nil, nil)
	if err := s.RegisterMachineAuth("metrics", access.MetricsAuth("fixture-metrics-token")); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterMachineAuth("disabled", access.MetricsAuth("")); err != nil {
		t.Fatal(err)
	}
	s.Freeze()
	r := httpx.NewRouter(httpx.RouterDeps{AuthenticateMachine: s.AuthenticateMachine})
	for _, kind := range []string{"metrics", "disabled"} {
		r.Handle("GET /api/"+kind, access.Machine(kind), func(w http.ResponseWriter, _ *http.Request) error {
			w.WriteHeader(http.StatusNoContent)
			return nil
		})
	}
	for _, tc := range []struct {
		kind, credential string
		code             int
	}{
		{"metrics", "", 401},
		{"metrics", "Bearer wrong", 401},
		{"metrics", "Bearer fixture-metrics-token", 204},
		{"disabled", "Bearer fixture-metrics-token", 404},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/"+tc.kind, nil)
		req.Header.Set("Authorization", tc.credential)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatalf("machine %s got %d, want %d", tc.kind, w.Code, tc.code)
		}
	}
}
