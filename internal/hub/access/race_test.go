package access_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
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

// A session revoked or an account disabled after the request was authenticated is refused inside the write that
// rechecks access, and the write changes nothing (S0-ACC-1); so is a caller without two-factor sign-in once the
// workspace requires it (S18-WS-2).
func TestS0_ACC_1_S18_WS_2_RecheckRefusesLostAccessInsideWrite(t *testing.T) {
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
	write := func(fn func(ctx context.Context, tx *db.Tx) error) {
		t.Helper()
		if err := d.Write(t.Context(), func(tx *db.Tx) error { return fn(tx.Context(), tx) }); err != nil {
			t.Fatal(err)
		}
	}
	write(func(ctx context.Context, tx *db.Tx) error {
		if err := users.Create(ctx, tx, users.NewUser{ID: "user", Email: "user@test.local", Name: "User", Lang: "en", TZ: "UTC", PasswordHash: "$argon2id$fixture"}); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, "workspace", "Original", "ws"); err != nil {
			return err
		}
		return workspaces.AddMember(ctx, tx, "workspace", "user", "developer")
	})
	r := httpx.NewRouter(httpx.RouterDeps{
		Clock: f,
		Authenticate: func(r *http.Request) (*http.Request, httpx.Identity, error) {
			return s.Authenticate(r, false)
		},
		ResolveWorkspace: s.ResolveWorkspace,
	})
	r.Workspace("/api/watchet/w/{ws}").Handle("POST /race", access.Developer, func(_ http.ResponseWriter, r *http.Request) error {
		session, ok := access.SessionFrom(r.Context())
		if !ok {
			return errors.New("session context missing")
		}
		write(func(ctx context.Context, tx *db.Tx) error {
			switch r.Header.Get("X-Race") {
			case "disable":
				return users.SetDisabled(ctx, tx, "user", true)
			case "totp":
				return workspaces.SetTOTPRequired(ctx, tx, "workspace", true)
			}
			return auth.RevokeSession(ctx, tx, "user", session.ID)
		})
		ctx := r.Context()
		return d.Write(ctx, func(tx *db.Tx) error {
			if err := s.Require(ctx, tx, "invite.revoke", "workspace"); err != nil {
				return err
			}
			return workspaces.Rename(ctx, tx, "workspace", "Unauthorized")
		})
	})
	for _, tc := range []struct {
		race   string
		status int
	}{{"revoke", http.StatusUnauthorized}, {"totp", http.StatusForbidden}, {"disable", http.StatusUnauthorized}} {
		race := tc.race
		var token string
		write(func(ctx context.Context, tx *db.Tx) error {
			var err error
			_, token, err = a.NewSession(ctx, tx, "user", netip.Addr{}, "")
			return err
		})
		req := httptest.NewRequest(http.MethodPost, "/api/watchet/w/ws/race", nil)
		cookie := httptest.NewRecorder()
		auth.WriteCookie(cookie, false, token, time.Hour)
		req.AddCookie(cookie.Result().Cookies()[0])
		req.Header.Set("X-Race", race)
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		if out.Code != tc.status {
			t.Fatalf("%s: status %d", race, out.Code)
		}
		w, err := workspaces.ByID(t.Context(), d.Reader(), "workspace")
		if err != nil || w.Name != "Original" {
			t.Fatalf("%s: the write changed the workspace", race)
		}
		write(func(ctx context.Context, tx *db.Tx) error {
			return workspaces.SetTOTPRequired(ctx, tx, "workspace", false)
		})
	}
}
