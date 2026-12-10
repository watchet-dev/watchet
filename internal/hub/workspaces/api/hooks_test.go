package api_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type hooks struct{ events chan string }

func (hooks) Name() string { return "workspace_test_hooks" }
func (h hooks) Register(a *app.App, _ *httpx.Router) error {
	service := a.Workspaces
	for _, label := range []string{"first", "second"} {
		if err := service.OnCreate(func(ctx context.Context, tx *db.Tx, ws workspaces.Workspace) error {
			if strings.HasPrefix(ws.Name, "Fail") {
				return errors.New("injected create failure")
			}
			return h.record(ctx, tx, ws, label+":"+ws.Name)
		}); err != nil {
			return err
		}
	}
	if err := service.OnStatusChange(func(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, from, to workspaces.Status) error {
		if strings.HasPrefix(ws.Name, "Fail") {
			return errors.New("injected status failure")
		}
		return h.record(ctx, tx, ws, string(from)+":"+string(to))
	}); err != nil {
		return err
	}
	if err := service.OnMemberChange(func(_ context.Context, tx *db.Tx, event workspaces.MemberEvent) error {
		tx.AfterCommit(func() { h.events <- event.Kind })
		return nil
	}); err != nil {
		return err
	}
	return service.RegisterCounter("fixture_objects", func(context.Context, db.Querier, string) (int64, error) { return 17, nil })
}

func (h hooks) record(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, event string) error {
	got, err := workspaces.ByID(ctx, tx, ws.ID)
	if err != nil {
		return err
	}
	if got.Status != ws.Status {
		return errors.New("hook did not see changed row")
	}
	tx.AfterCommit(func() { h.events <- event })
	return nil
}
func (hooks) Start(context.Context) error { return nil }
func (hooks) Stop(context.Context) error  { return nil }

func TestS0_WS_7_S0_WS_8_hooks(t *testing.T) {
	fixture := hooks{events: make(chan string, 16)}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture))
	a := h.Login(apptest.AdminEmail, apptest.Password)
	create := func(name string) *apptest.Response {
		return a.Do("POST", root+"/workspaces", map[string]string{"name": name})
	}
	for len(fixture.events) > 0 {
		<-fixture.events
	}
	want(t, create("Fail create"), 500, "internal")
	if n := len(h.Read(t, "SELECT id FROM workspaces WHERE name = 'Fail create'")); n != 0 {
		t.Fatal("failed create persisted")
	}
	r := create("Hook workspace")
	want(t, r, 201, "")
	var ws struct {
		ID, Slug string
		Counts   map[string]int
	}
	r.Decode(&ws)
	if ws.Counts["fixture_objects"] != 17 {
		t.Fatal("missing registered count")
	}
	next := func(expected string) {
		t.Helper()
		select {
		case got := <-fixture.events:
			if got != expected {
				t.Fatalf("hook event %q, want %q", got, expected)
			}
		default:
			t.Fatalf("missing hook event %q", expected)
		}
	}
	next("first:Hook workspace")
	next("second:Hook workspace")
	next("create")
	workspace := root + "/workspaces/" + ws.ID
	suspend := func() *apptest.Response {
		return a.Do("POST", workspace+"/suspend", nil, apptest.Confirm("workspace.suspend", ws.ID))
	}
	want(t, suspend(), 200, "")
	next("active:suspended")
	want(t, a.Do("PATCH", workspace, map[string]string{"name": "Fail status"}), 200, "")
	want(t, a.Do("POST", workspace+"/resume", nil, apptest.Confirm("workspace.resume", ws.ID)), 500, "internal")
	if n := len(h.Read(t, "SELECT id FROM workspaces WHERE id=? AND status='suspended'", ws.ID)); n != 1 {
		t.Fatal("failed transition persisted")
	}
	if n := len(h.Read(t, "SELECT id FROM audit_log WHERE workspace_id=? AND action='workspace.resume'", ws.ID)); n != 0 {
		t.Fatal("failed transition audited")
	}
	members := root + "/w/" + ws.Slug + "/members/self"
	// The creating admin owns the workspace, so a self-add is refused and raises no member event.
	want(t, a.Do("POST", members, map[string]string{"role": "developer"}, apptest.Confirm("member.self", ws.ID)), 403, "owner_protected")
	if len(fixture.events) != 0 {
		t.Fatal("refused self-add raised an event")
	}
}
