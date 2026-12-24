// Package api serves workspace, member and invitation routes.
package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const root = "/api/watchet"

// Routes serves the workspace API using the app-scoped services.
type Routes struct {
	DB                                  *db.DB
	Access                              *access.Service
	Auth                                *auth.Service
	Workspaces                          *workspaces.Service
	Clock                               clock.Clock
	Origins                             func() (string, string)
	inviteLimit, viewLimit, acceptLimit *ratelimit.Limiter
	joinNet                             *ratelimit.Limiter
	joins                               *ratelimit.InWork
}

// maxJoinBody fits the longest names and password, also when every character is escaped.
const maxJoinBody = 8 << 10

// Register mounts the workspace routes and their policies.
func (a *Routes) Register(r *httpx.Router) {
	a.inviteLimit = ratelimit.New(a.Clock, ratelimit.Rule{Name: "invite_create", Events: 20, Per: time.Hour}, 4096)
	a.viewLimit = ratelimit.New(a.Clock, ratelimit.Rule{Name: "join_view", Events: 30, Per: 15 * time.Minute}, 4096)
	a.acceptLimit = ratelimit.New(a.Clock, ratelimit.Rule{Name: "join_accept", Events: 10, Per: 15 * time.Minute}, 4096)
	a.joinNet = ratelimit.New(a.Clock, ratelimit.Rule{Name: "join_net", Events: 200, Per: 15 * time.Minute}, 4096)
	a.joins = ratelimit.NewInWork(20, 100, 1000)
	r.Handle("GET "+root+"/workspaces", access.Session, a.list)
	r.Handle("POST "+root+"/workspaces", access.Admin, a.create)
	r.Handle("PATCH "+root+"/workspaces/{id}", access.Admin, a.rename)
	for _, name := range []string{"suspend", "resume", "delete", "restore"} {
		r.Handle("POST "+root+"/workspaces/{id}/"+name, access.Admin, a.transition(name))
	}
	ws := r.Workspace(root + "/w/{ws}")
	ws.Handle("GET /members", access.MemberOrAdmin, a.listMembers)
	ws.Handle("GET /audit", access.MemberOrAdmin, a.listAudit)
	r.Handle("GET "+root+"/audit", access.Admin, a.listAudit)
	ws.Handle("PATCH /members/{userId}", access.Permitted(workspaces.PermMembersManage), a.changeMember("member.update"))
	ws.Handle("DELETE /members/{userId}", access.Permitted(workspaces.PermMembersRemove), a.changeMember("member.remove"))
	ws.Handle("POST /members/self", access.Admin, a.changeMember("member.self"))
	ws.Handle("POST /owner", access.Owner, a.transferOwner)
	ws.Handle("PATCH /settings", access.Owner, a.patchSettings)
	ws.Handle("GET /invites", access.Permitted(workspaces.PermInvitesManage), a.listInvites)
	ws.Handle("POST /invites", access.Permitted(workspaces.PermInvitesManage), a.createInvite)
	ws.Handle("DELETE /invites/{id}", access.Permitted(workspaces.PermInvitesManage), a.revokeInvite)
	r.Handle("POST "+root+"/workspaces/{id}/owner", access.Admin, a.adminTransferOwner)
	r.Handle("POST "+root+"/workspaces/{id}/ownership-invite", access.Admin, a.createOwnershipInvite)
	r.Handle("GET "+root+"/workspace-invites", access.Admin, a.listInvites)
	r.Handle("POST "+root+"/workspace-invites", access.Admin, a.createWorkspaceInvite)
	r.Handle("DELETE "+root+"/workspace-invites/{id}", access.Admin, a.revokeInvite)
	r.Handle("POST "+root+"/join/view", access.Public, a.joinView, httpx.BodyLimit(maxJoinBody))
	r.Handle("POST "+root+"/join/accept", access.Public, a.joinAccept, httpx.BodyLimit(maxJoinBody))
}

func fault(status int, code, message string) error {
	return &httpx.Error{Status: status, Code: code, Message: message}
}

func found(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return fault(404, "not_found", "not found")
	}
	return err
}

type workspaceView struct {
	ID      string            `json:"id"`
	Slug    string            `json:"slug"`
	Name    string            `json:"name"`
	Status  workspaces.Status `json:"status"`
	PurgeAt *int64            `json:"purge_at"`
	Created int64             `json:"created"`
	Role    *string           `json:"role"`
	// Owner is shown to hub admins only.
	Owner  *workspaces.MemberDetails `json:"owner,omitempty"`
	Counts map[string]int64          `json:"counts,omitempty"`
}

func (a *Routes) view(ctx context.Context, q db.Querier, w workspaces.ListedWorkspace, admin bool) (workspaceView, error) {
	view := workspaceView{ID: w.ID, Slug: w.Slug, Name: w.Name, Status: w.Status, PurgeAt: w.PurgeAt, Created: w.Created, Role: w.Role}
	if !admin {
		return view, nil
	}
	counts, err := a.Workspaces.Counts(ctx, q, w.ID)
	if err != nil {
		return view, err
	}
	view.Counts = counts
	owner, err := workspaces.OwnerOf(ctx, q, w.ID)
	if errors.Is(err, db.ErrNotFound) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	details, err := workspaces.ReadMember(ctx, q, w.ID, owner)
	view.Owner = &details.User
	return view, err
}

func (a *Routes) list(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	user, _ := access.UserFrom(ctx)
	status := workspaces.Status(r.URL.Query().Get("status"))
	switch status {
	case "":
	case workspaces.Active, workspaces.Suspended, workspaces.Deleted:
		if !user.IsAdmin {
			return fault(400, "bad_request", "status filter requires administrator")
		}
	default:
		return fault(400, "bad_request", "invalid workspace status")
	}
	var name, id string
	if page.HasCursor() {
		if err := page.DecodeCursor(&name, &id); err != nil {
			return err
		}
	}
	q := a.DB.Reader()
	rows, err := workspaces.List(ctx, q, user.ID, user.IsAdmin, status, name, id, page.Limit+1)
	if err != nil {
		return err
	}
	views := make([]workspaceView, 0, len(rows))
	for _, row := range rows {
		view, err := a.view(ctx, q, row, user.IsAdmin)
		if err != nil {
			return err
		}
		views = append(views, view)
	}
	return httpx.WritePage(w, page, views, func(v workspaceView) []any { return []any{v.Name, v.ID} })
}

type nameBody struct {
	Name string `json:"name"`
}

func (b nameBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	f.Add("name", httpx.NameError(b.Name))
	return f
}

type createBody struct {
	nameBody
	Slug *string `json:"slug"`
}

func (b createBody) Validate() httpx.FieldErrors {
	f := b.nameBody.Validate()
	if b.Slug != nil {
		f.Add("slug", httpx.SlugError(*b.Slug))
	}
	return f
}

func chooseSlug(ctx context.Context, q db.Querier, b createBody) (string, error) {
	var base string
	if b.Slug != nil {
		base = *b.Slug
	} else {
		base = workspaces.DeriveSlug(b.Name)
	}
	slug := base
	for n := 2; n <= 100; n++ {
		_, err := workspaces.BySlug(ctx, q, slug)
		if errors.Is(err, db.ErrNotFound) {
			return slug, nil
		}
		if err != nil {
			return "", err
		}
		if b.Slug != nil || n == 100 {
			break
		}
		suffix := "-" + strconv.Itoa(n)
		slug = strings.TrimRight(base[:min(len(base), 40-len(suffix))], "-") + suffix
	}
	return "", fault(409, "slug_taken", "workspace slug is taken")
}

func (a *Routes) writeWorkspace(w http.ResponseWriter, r *http.Request, action, id string, status int, change func(context.Context, *db.Tx) (any, error)) error {
	ctx := r.Context()
	var result workspaceView
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, action, ""); err != nil {
			return err
		}
		if a.Access.NeedsConfirm(action) {
			if err := a.Access.RequireConfirm(ctx, tx, action, id); err != nil {
				return err
			}
		}
		meta, err := change(ctx, tx)
		if err != nil {
			return err
		}
		workspace, err := workspaces.ByID(ctx, tx, id)
		if err != nil {
			return err
		}
		row := workspaces.ListedWorkspace{Workspace: workspace}
		user, _ := access.UserFrom(ctx)
		m, err := workspaces.MemberByID(ctx, tx, id, user.ID)
		if err == nil {
			row.Role = &m.Role
		} else if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		result, err = a.view(ctx, tx, row, true)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Action: action, WorkspaceID: &id, TargetType: "workspace", TargetID: id, Meta: meta})
	})
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, status, result)
}

func (a *Routes) create(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[createBody](r)
	if err != nil {
		return err
	}
	id := db.NewID(a.Clock)
	return a.writeWorkspace(w, r, "workspace.create", id, 201, func(ctx context.Context, tx *db.Tx) (any, error) {
		admin, _ := access.UserFrom(ctx)
		return a.createWorkspace(ctx, tx, id, b, admin.ID)
	})
}

type createMeta struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// createWorkspace is the one create path: the admin's direct create (D-8) and the new-workspace invite (S6-INV-3).
// The creator becomes the owner; no notice is raised.
func (a *Routes) createWorkspace(ctx context.Context, tx *db.Tx, id string, b createBody, ownerID string) (createMeta, error) {
	slug, err := chooseSlug(ctx, tx, b)
	if err != nil {
		return createMeta{}, err
	}
	name := strings.TrimSpace(b.Name)
	if err := workspaces.Create(ctx, tx, id, name, slug); err != nil {
		return createMeta{}, err
	}
	ws, err := workspaces.ByID(ctx, tx, id)
	if err != nil {
		return createMeta{}, err
	}
	if err := a.Workspaces.RunCreate(ctx, tx, ws); err != nil {
		return createMeta{}, err
	}
	if err := workspaces.AddMemberWith(ctx, tx, id, ownerID, workspaces.RoleOwner, nil); err != nil {
		return createMeta{}, err
	}
	meta := createMeta{name, slug}
	if err := a.Workspaces.RunMemberChange(ctx, tx, workspaces.MemberEvent{
		Kind: "create", WorkspaceID: id, UserID: ownerID, ActorID: ownerID, Role: workspaces.RoleOwner,
	}); err != nil {
		return meta, err
	}
	return meta, nil
}

type changeMeta struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (a *Routes) rename(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[nameBody](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	return a.writeWorkspace(w, r, "workspace.rename", id, 200, func(ctx context.Context, tx *db.Tx) (any, error) {
		ws, err := workspaces.ByID(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if ws.Status == workspaces.Deleted {
			return nil, fault(409, "workspace_deleted", "workspace is deleted")
		}
		name := strings.TrimSpace(b.Name)
		return changeMeta{ws.Name, name}, workspaces.Rename(ctx, tx, id, name)
	})
}

func (a *Routes) transition(name string) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id := r.PathValue("id")
		return a.writeWorkspace(w, r, "workspace."+name, id, 200, func(ctx context.Context, tx *db.Tx) (any, error) {
			ws, err := workspaces.ByID(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			from := ws.Status
			to, err := nextStatus(ws, name, tx.Now().UnixMilli())
			if err != nil {
				return nil, err
			}
			if err := workspaces.SetStatus(ctx, tx, id, to); err != nil {
				return nil, err
			}
			ws, err = workspaces.ByID(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			return struct {
				From    workspaces.Status `json:"from_status"`
				PurgeAt *int64            `json:"purge_at,omitempty"`
			}{from, ws.PurgeAt}, a.Workspaces.RunStatusChange(ctx, tx, ws, from)
		})
	}
}

func nextStatus(ws workspaces.Workspace, operation string, now int64) (workspaces.Status, error) {
	if ws.Status == workspaces.Deleted && operation != "restore" {
		return "", fault(409, "workspace_deleted", "workspace is deleted")
	}
	switch {
	case operation == "suspend" && ws.Status == workspaces.Active:
		return workspaces.Suspended, nil
	case operation == "resume" && ws.Status == workspaces.Suspended:
		return workspaces.Active, nil
	case operation == "delete" && ws.Status != workspaces.Deleted:
		return workspaces.Deleted, nil
	case operation == "restore" && ws.Status == workspaces.Deleted:
		if ws.PurgeAt == nil || now >= *ws.PurgeAt {
			return "", fault(409, "purge_due", "workspace purge is due")
		}
		return workspaces.Active, nil
	}
	return "", fault(409, "invalid_state", "invalid workspace state")
}

// ReportLimits writes the invite and join rules' rejected decision counts.
func (a *Routes) ReportLimits(counts map[string]uint64) {
	for _, limiter := range []*ratelimit.Limiter{a.inviteLimit, a.viewLimit, a.acceptLimit, a.joinNet} {
		limiter.Report(counts)
	}
}
