package apptest

import (
	"context"
	"net/http"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/alerting/alerttest"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	// AdminEmail is the default fixture administrator's address.
	AdminEmail = "admin@test.local"
	// Password is the shared password for fixture users.
	Password = "fixture account password"

	fixtureMetricsToken = "fixture-metrics-token-for-loopback-tests"
	apiRoot             = "/api/watchet"
)

// WithAdmin creates the default fixture administrator, as `watchet user create-admin` does, and workspace "w"
// (slug "ws") with the administrator as a developer.
func WithAdmin() Option { return func(h *Hub) { h.admin = true } }

func (h *Hub) createAdmin() {
	h.t.Helper()
	ctx := h.t.Context()
	hash, err := h.app.Auth.HashPassword(ctx, Password)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := h.app.DB.Write(ctx, func(tx *db.Tx) error {
		id, workspace := db.NewID(h.clock), db.NewID(h.clock)
		if err := users.Create(ctx, tx, users.NewUser{
			ID: id, Email: AdminEmail, PasswordHash: hash, Name: "Fixture Administrator", Lang: "en", TZ: "UTC", IsAdmin: true,
		}); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, workspace, "w", "ws"); err != nil {
			return err
		}
		if err := allowHubStorage(ctx, tx, workspace); err != nil {
			return err
		}
		return workspaces.AddMember(ctx, tx, workspace, id, "developer")
	}); err != nil {
		h.t.Fatal(err)
	}
}

// allowHubStorage lets fixture workspaces keep dumps in hub storage, as the workspaces that existed before the
// switch do (S14-HST-1); tests of the switch turn it off.
func allowHubStorage(ctx context.Context, tx *db.Tx, ids ...string) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE workspaces SET allow_hub_storage=1 WHERE id=?", id); err != nil {
			return err
		}
	}
	return nil
}

// Login signs in through the production login endpoint.
func (h *Hub) Login(email, password string) *Client {
	h.t.Helper()
	client := h.Anon()
	response := client.Do("POST", apiRoot+"/auth/login", map[string]string{"email": email, "password": password})
	if response.Status() != 200 {
		h.t.Fatalf("fixture login: %d %s", response.Status(), response.Code())
	}
	client.password = password
	return client
}

// Confirm obtains a token with the client's password and attaches it to the request.
func Confirm(action, target string) ReqOption {
	return func(c *Client, req *http.Request) {
		c.hub.t.Helper()
		response := c.do(req.Context(), "POST", apiRoot+"/auth/confirm", map[string]string{
			"password": c.password, "action": action, "target": target,
		})
		if response.Status() != 200 {
			c.hub.t.Fatalf("fixture confirm: %d %s", response.Status(), response.Code())
		}
		var confirmation struct {
			Token string `json:"confirm_token"`
		}
		response.Decode(&confirmation)
		req.Header.Set("X-Watchet-Confirm", confirmation.Token)
	}
}

// Seed contains the authenticated actors and the two workspaces for policy tests.
type Seed struct {
	Other, Obs, Dev, Adm, Mach *Client
	W, W2                      workspaces.Workspace
}

// Seed inserts workspace policy fixtures and signs them in through HTTP.
func (h *Hub) Seed() Seed {
	h.t.Helper()
	ctx := h.t.Context()
	hash, err := h.app.Auth.HashPassword(ctx, Password)
	if err != nil {
		h.t.Fatal(err)
	}
	w := db.NewID(h.clock)
	w2 := db.NewID(h.clock)
	actors := []struct{ email, role, workspace string }{
		{"other@test.local", "developer", w2},
		{"obs@test.local", "observer", w},
		{"dev@test.local", "developer", w},
	}
	if err := h.app.DB.Write(ctx, func(tx *db.Tx) error {
		if err := workspaces.Create(ctx, tx, w, "Workspace W", "matrix-w"); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, w2, "Workspace W2", "matrix-w2"); err != nil {
			return err
		}
		if err := allowHubStorage(ctx, tx, w, w2); err != nil {
			return err
		}
		for _, actor := range actors {
			id := db.NewID(h.clock)
			if err := users.Create(ctx, tx, users.NewUser{
				ID: id, Email: actor.email, PasswordHash: hash, Name: actor.role, Lang: "en", TZ: "UTC",
			}); err != nil {
				return err
			}
			if err := workspaces.AddMember(ctx, tx, actor.workspace, id, actor.role); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		h.t.Fatal(err)
	}
	var fixture Seed
	fixture.W, err = workspaces.ByID(ctx, h.app.DB.Reader(), w)
	if err != nil {
		h.t.Fatal(err)
	}
	fixture.W2, err = workspaces.ByID(ctx, h.app.DB.Reader(), w2)
	if err != nil {
		h.t.Fatal(err)
	}
	fixture.Other = h.Login(actors[0].email, Password)
	fixture.Obs = h.Login(actors[1].email, Password)
	fixture.Dev = h.Login(actors[2].email, Password)
	fixture.Adm = h.Login(AdminEmail, Password)
	fixture.Mach = h.Anon()
	fixture.Mach.bearer = strings.TrimSpace(h.env["WATCHET_METRICS_TOKEN"])
	return fixture
}

// WithTestSource registers the alerttest module: source "test", its kinds and the t-alert routes.
func WithTestSource() Option {
	return WithModules(alerttest.New())
}
