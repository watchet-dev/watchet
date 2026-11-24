package apptest

import (
	"net/http"
	"regexp"
	"strings"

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

var setupCodePattern = regexp.MustCompile(`(?:setup_code=|"setup_code":")([0-9A-Z]{4}-[0-9A-Z]{4}-[0-9A-Z]{4})`)

// WithSetup completes setup with the default fixture administrator.
func WithSetup() Option { return func(h *Hub) { h.setup = true } }

// SetupCode returns the latest setup code captured from the first-run log.
func (h *Hub) SetupCode() string {
	matches := setupCodePattern.FindAllStringSubmatch(h.Logs(), -1)
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1][1]
}

func (h *Hub) completeSetup() {
	h.t.Helper()
	client := h.Anon()
	body := map[string]string{
		"code": h.SetupCode(), "email": AdminEmail, "name": "Fixture Administrator", "password": Password,
		"lang": "en", "tz": "UTC", "workspace_name": "w", "workspace_slug": "ws",
	}
	if h.env["WATCHET_PUBLIC_URL"] == "" {
		body["public_url"] = h.URL()
	}
	if response := client.Do("POST", apiRoot+"/setup", body); response.Status() != 201 {
		h.t.Fatalf("fixture setup: %d %s", response.Status(), response.Code())
	}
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
