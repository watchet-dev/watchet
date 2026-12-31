// Package api serves server identity and enrollment routes.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	manage  = "server.manage"
	rotate  = "server.rotate_token"
	remove  = "server.delete"
	command = "server.command"
)

type Routes struct {
	DB             *db.DB
	Access         *access.Service
	Servers        *servers.Service
	Clock          clock.Clock
	Origins        func() (public, machine string)
	Commands       CommandStore
	ReleaseVersion string
	Update         func(context.Context, *db.Tx, string) (string, error)
	CallInfo       func(context.Context, string, func(context.Context, *db.Tx) error) (string, error)
	enrollLimit    *ratelimit.Limiter
	commandLimit   *ratelimit.Limiter
}

func (a *Routes) Register(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "server.list", Policy: access.Member, Workspace: true},
		{Name: manage, Policy: access.Permitted(workspaces.PermServersManage), Workspace: true, Write: true},
		{Name: rotate, Policy: access.Permitted(workspaces.PermServersManage), Workspace: true, Write: true, Confirm: true},
		{Name: remove, Policy: access.Permitted(workspaces.PermServersManage), Workspace: true, Write: true, Confirm: true},
		{Name: command, Policy: access.Permitted(workspaces.PermServersCommands), Workspace: true, Write: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	a.enrollLimit = ratelimit.New(a.Clock, ratelimit.Rule{Name: "agent_enroll", Events: 10, Per: 15 * time.Minute}, 4096)
	a.commandLimit = ratelimit.New(a.Clock, ratelimit.Rule{Name: "servers.command", Events: 10, Per: time.Minute}, 4096)
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /servers", access.Member, a.list,
		httpx.Open("List servers", "q", "limit", "cursor"))
	ws.Handle("POST /servers", access.Permitted(workspaces.PermServersManage), a.create,
		httpx.Open("Create a server and get the code its agent installs with"))
	ws.Handle("POST /servers/bulk", access.Permitted(workspaces.PermServersManage), a.bulk,
		httpx.Open("Move, mute or unmute up to 100 servers"))
	ws.Handle("GET /servers/{id}", access.Member, a.get,
		httpx.Open("Read a server"))
	ws.Handle("PATCH /servers/{id}", access.Permitted(workspaces.PermServersManage), a.patch,
		httpx.Open("Change a server, or mute it with muted_until_ms"),
		httpx.Takes("name", "tags", "muted_until_ms", "docker_enabled", "docker_alert_removed", "sample_interval_s",
			"send_interval_s", "disk_interval_s", "mounts_exclude", "nic_exclude"))
	ws.Handle("POST /servers/{id}/rotate-token", access.Permitted(workspaces.PermServersManage), a.rotate, httpx.Confirm(rotate))
	ws.Handle("DELETE /servers/{id}", access.Permitted(workspaces.PermServersManage), a.delete, httpx.Confirm(remove))
	ws.Handle("GET /servers/{id}/commands", access.Member, a.listCommands,
		httpx.Open("List the commands a server got, newest first", "state", "name", "limit", "cursor"))
	ws.Handle("POST /servers/{id}/commands", access.Permitted(workspaces.PermServersCommands), a.runCommand, httpx.Deadline(30*time.Second))
	r.Handle("POST /api/watchet/agent/enroll", access.Public, a.enroll, httpx.Hosts(httpx.MachineHost), httpx.BodyLimit(4<<10), httpx.PreBody(a.checkEnroll))
	return nil
}

func (a *Routes) list(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	query := r.URL.Query().Get("q")
	if len(query) > 80 {
		return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "q exceeds 80 bytes"}
	}
	var name, id string
	if page.HasCursor() {
		if err := page.DecodeCursor(&name, &id); err != nil {
			return err
		}
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Servers.List(ctx, ws.ID, query, name, id, page.Limit+1)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].ReleaseVersion = a.ReleaseVersion
	}
	return httpx.WritePage(w, page, items, func(s servers.Server) []any { return []any{s.Name, s.ID} })
}

func (a *Routes) get(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	item, err := a.Servers.Get(ctx, a.DB.Reader(), ws.ID, r.PathValue("id"))
	if err != nil {
		return found(err)
	}
	item.ReleaseVersion = a.ReleaseVersion
	return httpx.JSON(w, http.StatusOK, item)
}

type createBody struct {
	Name    string   `json:"name"`
	Tags    []string `json:"tags"`
	GroupID *string  `json:"group_id"`
	RID     *string  `json:"rid"` // a repeated request makes no second server (S0-HTTP-20)
}

func (b createBody) Validate() httpx.FieldErrors {
	f := httpx.FieldErrors{}
	f.Add("rid", httpx.RIDError(b.RID))
	return f
}

type patchBody map[string]json.RawMessage

func (patchBody) Validate() httpx.FieldErrors { return nil }

type enrollBody struct {
	Code     string `json:"code"`
	Hostname string `json:"hostname"`
	HubURL   string `json:"hub_url"`
}

func (b enrollBody) Validate() httpx.FieldErrors {
	if _, ok := parseOrigin(b.HubURL); b.HubURL != "" && !ok {
		return httpx.FieldErrors{"hub_url": {Code: "invalid", Message: "must be an http or https origin"}}
	}
	return nil
}

// hubMismatch names the machine URL to an agent that enrolls through another origin (S1-SRV-3).
type hubMismatch struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	HubURL    string `json:"hub_url"`
	RequestID string `json:"request_id"`
}

func (a *Routes) create(w http.ResponseWriter, r *http.Request) error {
	body, err := httpx.Decode[createBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return write(a, w, r, manage, http.StatusCreated, func(tx *db.Tx, ws, actor string) (servers.Enrollment, error) {
		return a.Servers.Create(ctx, tx, ws, actor, body.Name, body.Tags, body.GroupID, body.RID)
	})
}

func (a *Routes) patch(w http.ResponseWriter, r *http.Request) error {
	body, err := httpx.Decode[patchBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return write(a, w, r, manage, http.StatusOK, func(tx *db.Tx, ws, actor string) (servers.Server, error) {
		item, err := a.Servers.Patch(ctx, tx, ws, r.PathValue("id"), actor, body)
		item.ReleaseVersion = a.ReleaseVersion
		return item, err
	})
}

// bulk moves, mutes or unmutes several servers, each as its single-item route would (S17-BLK-1); servers have
// no bulk delete or pause (S17-BLK-2).
func (a *Routes) bulk(w http.ResponseWriter, r *http.Request) error {
	req, err := httpx.Decode[groups.Request](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	b, err := groups.Check(ctx, a.DB.Reader(), ws.ID, req, a.Clock.Now(), groups.Move, groups.Mute, groups.Unmute)
	if err != nil {
		return err
	}
	results, err := groups.Run(ctx, a.DB, b.IDs, func(ctx context.Context, tx *db.Tx, id string) error {
		if err := a.Access.Require(ctx, tx, manage, ws.ID); err != nil {
			return err
		}
		return a.Servers.Bulk(ctx, tx, ws.ID, user.ID, id, b)
	})
	if err != nil {
		return err
	}
	return groups.Respond(w, results)
}

func (a *Routes) rotate(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	return write(a, w, r, rotate, http.StatusOK, func(tx *db.Tx, ws, actor string) (servers.Enrollment, error) {
		return a.Servers.Rotate(ctx, tx, ws, r.PathValue("id"), actor)
	})
}

func (a *Routes) delete(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	return write(a, w, r, remove, http.StatusNoContent, func(tx *db.Tx, ws, actor string) (struct{}, error) {
		return struct{}{}, a.Servers.Delete(ctx, tx, ws, r.PathValue("id"), actor)
	})
}

func write[T any](a *Routes, w http.ResponseWriter, r *http.Request, action string, status int, run func(tx *db.Tx, ws, actor string) (T, error)) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	var item T
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, action, ws.ID); err != nil {
			return err
		}
		if id := r.PathValue("id"); id != "" {
			exists, err := a.Servers.Exists(ctx, tx, ws.ID, id)
			if err != nil {
				return err
			}
			if !exists {
				return db.ErrNotFound
			}
			if a.Access.NeedsConfirm(action) {
				if err := a.Access.RequireConfirm(ctx, tx, action, id); err != nil {
					return err
				}
			}
		}
		var err error
		item, err = run(tx, ws.ID, user.ID)
		return err
	})
	if err != nil {
		return found(err)
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return nil
	}
	return httpx.JSON(w, status, item)
}

func (a *Routes) checkEnroll(r *http.Request) error {
	public, machine := a.Origins()
	if public != "" && machine != "" {
		ui, err := url.Parse(public)
		if err != nil {
			return err
		}
		agent, err := url.Parse(machine)
		if err != nil {
			return err
		}
		if sameAuthority(r.Host, ui) && !sameAuthority(r.Host, agent) {
			return &httpx.Error{Status: http.StatusMisdirectedRequest, Code: "misdirected_request", Message: "misdirected request"}
		}
	}
	if ok, wait := a.enrollLimit.Allow(ratelimit.IPKey(httpx.ClientIP(r.Context()))); !ok {
		return auth.RateLimited{RetryAfter: wait}
	}
	return nil
}

func (a *Routes) enroll(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	body, err := httpx.Decode[enrollBody](r)
	if err != nil {
		return err
	}
	// Accept: text/plain asks for agent.env lines, which the install script reads without a JSON parser.
	lines := r.Header.Get("Accept") == "text/plain"
	// The origin is checked before the code is spent: the agent refuses a token issued for another origin.
	if _, machine := a.Origins(); body.HubURL != "" && !sameOrigin(body.HubURL, machine) {
		if lines {
			return writeLines(w, http.StatusConflict, "WATCHET_ERROR", "hub_url_mismatch", "WATCHET_HUB_URL", machine)
		}
		return httpx.JSON(w, http.StatusConflict, hubMismatch{
			Code: "hub_url_mismatch", Message: "enroll through the hub's machine URL", HubURL: machine, RequestID: httpx.RequestID(ctx),
		})
	}
	result, err := a.Servers.Enroll(ctx, body.Code, body.Hostname)
	if lines && errors.Is(err, servers.ErrEnrollInvalid) {
		return writeLines(w, http.StatusForbidden, "WATCHET_ERROR", "enroll_invalid")
	}
	if err != nil {
		return err
	}
	if lines {
		return writeLines(w, http.StatusOK, "WATCHET_HUB_URL", result.HubURL, "WATCHET_AGENT_TOKEN", result.Token)
	}
	return httpx.JSON(w, http.StatusOK, result)
}

// writeLines answers with KEY=value lines; each value is a fixed code, the machine URL or a token.
func writeLines(w http.ResponseWriter, status int, pairs ...string) error {
	var body strings.Builder
	for i := 0; i+1 < len(pairs); i += 2 {
		body.WriteString(pairs[i] + "=" + pairs[i+1] + "\n")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, err := io.WriteString(w, body.String())
	return err
}

func parseOrigin(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil ||
		u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, false
	}
	return u, true
}

func sameOrigin(raw, machine string) bool {
	agent, ok := parseOrigin(raw)
	hub, hubOK := parseOrigin(machine)
	return ok && hubOK && agent.Scheme == hub.Scheme && sameAuthority(agent.Host, hub)
}

func sameAuthority(host string, origin *url.URL) bool {
	normalized := httpx.NormalizeHost(host, origin.Scheme)
	return normalized != "" && normalized == httpx.NormalizeHost(origin.Host, origin.Scheme)
}

func found(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	}
	return err
}
