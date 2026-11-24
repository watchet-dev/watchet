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
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type fixtureModule struct{}

func (fixtureModule) Name() string { return "fixture" }
func (fixtureModule) Register(_ *app.App, r *httpx.Router) error {
	r.Handle("GET /api/watchet/fixture", access.Public, func(w http.ResponseWriter, _ *http.Request) error {
		return httpx.JSON(w, 200, struct{ OK bool }{true})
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
