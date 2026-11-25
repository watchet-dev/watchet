package apptest_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type fixtureModule struct{}

func (fixtureModule) Name() string { return "fixture" }
func (fixtureModule) Register(a *app.App, r *httpx.Router) error {
	r.Handle("GET /api/watchet/fixture", access.Public, func(w http.ResponseWriter, _ *http.Request) error {
		return httpx.JSON(w, 200, struct{ OK bool }{true})
	})
	r.Handle("POST /api/watchet/fixture/confirm", access.Session, func(w http.ResponseWriter, req *http.Request) error {
		ctx := req.Context()
		if err := a.DB.Write(ctx, func(tx *db.Tx) error {
			return a.Access.RequireConfirm(ctx, tx, "settings.urls", "global")
		}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	return nil
}
func (fixtureModule) Start(context.Context) error { return nil }
func (fixtureModule) Stop(context.Context) error  { return nil }

func TestHarnessTLSHealthAndRestart(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithEnv(map[string]string{"WATCHET_LOG_FORMAT": "json"}), apptest.WithModules(fixtureModule{}))
	initial := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if !h.Clock().Now().Equal(initial) {
		t.Fatal("unexpected initial clock")
	}
	response := h.Anon().Do("GET", "/api/watchet/health", nil, apptest.Header("X-Fixture", "test"), apptest.FromIP("192.0.2.5"), apptest.CrossOrigin())
	var health struct{ OK bool }
	response.Decode(&health)
	if response.Status() != 200 || !health.OK || response.Header("Content-Type") != "application/json" ||
		response.Code() != "" || !response.Contains(`"ok":true`) {
		t.Fatalf("health: %d", response.Status())
	}
	h.Clock().Advance(time.Second)
	h.Restart()
	if !h.Clock().Now().Equal(initial.Add(time.Second)) {
		t.Fatal("restart reset fake clock")
	}
	if got := h.Anon().Do("GET", "/api/watchet/health", nil).Status(); got != 200 {
		t.Fatalf("health after restart: %d", got)
	}
	if len(h.Read(t, "SELECT id FROM settings")) != 1 || !strings.Contains(h.Logs(), `"level":`) {
		t.Fatal("missing fixture data or logs")
	}
}

func TestHarnessSetupLoginConfirmAndPersistence(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixtureModule{}))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	var confirmation struct {
		ConfirmToken string `json:"confirm_token"`
	}
	response := client.Do("POST", "/api/watchet/auth/confirm", map[string]string{"password": apptest.Password, "action": "settings.urls", "target": "global"})
	response.Decode(&confirmation)
	if response.Status() != 200 || !strings.HasPrefix(confirmation.ConfirmToken, "wtc_") {
		t.Fatalf("confirm: %d", response.Status())
	}
	if got := client.Do("POST", "/api/watchet/fixture/confirm", nil, apptest.Confirm("settings.urls", "global")).Status(); got != 204 {
		t.Fatalf("confirm request option: %d", got)
	}
	if response.Header("Cache-Control") != "no-store" {
		t.Fatal("confirm token response was cacheable")
	}
	h.Clock().Advance(time.Minute)
	before := h.Logs()
	h.Restart()
	if got := client.Do("GET", "/api/watchet/me", nil).Status(); got != 200 {
		t.Fatalf("persisted session: %d", got)
	}
	if strings.Count(h.Logs(), "no users yet") != strings.Count(before, "no users yet") {
		t.Fatal("restart logged the create-admin hint although users exist")
	}
	if got := client.Do("POST", "/api/watchet/fixture/confirm", nil, apptest.Header("X-Watchet-Confirm", confirmation.ConfirmToken)).Code(); got != "confirm_invalid" {
		t.Fatalf("confirmation survived restart: %s", got)
	}
}

func TestHarnessMatrixActors(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	seed := h.Seed()
	if seed.W.ID == seed.W2.ID || seed.W.Slug == seed.W2.Slug {
		t.Fatal("workspaces are not distinct")
	}
	for _, tc := range []struct {
		client  *apptest.Client
		content string
	}{
		{seed.Other, seed.W2.Slug},
		{seed.Obs, `"role":"observer"`},
		{seed.Dev, seed.W.Slug},
		{seed.Adm, `"is_admin":true`},
	} {
		res := tc.client.Do("GET", "/api/watchet/me", nil)
		if res.Status() != 200 || !res.Contains(tc.content) {
			t.Fatalf("fixture client did not have expected membership: %d", res.Status())
		}
	}
	if got := seed.Mach.Do("GET", "/api/watchet/me", nil).Status(); got != 401 {
		t.Fatalf("machine actor is a browser session: %d", got)
	}
}
