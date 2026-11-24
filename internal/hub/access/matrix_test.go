package access_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type matrixProbes struct{ router *httpx.Router }

func (*matrixProbes) Name() string { return "matrix_probes" }
func (m *matrixProbes) Register(_ *app.App, r *httpx.Router) error {
	m.router = r
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /t-member", access.Member, matrixOK)
	ws.Handle("POST /t-dev", access.Developer, matrixOK)
	return nil
}
func (*matrixProbes) Start(context.Context) error           { return nil }
func (*matrixProbes) Stop(context.Context) error            { return nil }
func matrixOK(w http.ResponseWriter, _ *http.Request) error { return httpx.JSON(w, 200, struct{}{}) }

// The complete matrix depends on routes from later WPs and the audit ID decision.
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

func TestWorkspaceMatrixProbes(t *testing.T) {
	h := apptest.New(t, apptest.WithSetup(), apptest.WithModules(new(matrixProbes)))
	s := h.Seed()
	clients := []*apptest.Client{h.Anon(), s.Other, s.Obs, s.Dev, s.Adm, s.Mach}
	prefix := "/api/watchet/w/" + s.W.Slug
	for _, row := range []struct {
		method, path string
		statuses     [6]int
	}{
		{"GET", "/t-member", [6]int{401, 404, 200, 200, 403, 401}},
		{"POST", "/t-dev", [6]int{401, 404, 403, 200, 403, 401}},
	} {
		for index, c := range clients {
			if got := c.Do(row.method, prefix+row.path, nil).Status(); got != row.statuses[index] {
				t.Errorf("%s %s actor %d: got %d, want %d", row.method, row.path, index, got, row.statuses[index])
			}
		}
	}
}
