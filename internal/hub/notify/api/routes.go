// Package api serves the notification channel and delivery history routes for workspaces and the hub.
package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	root = "/api/watchet"

	// HubRead and HubManage are the hub-level alerting actions; the alerting API registers them.
	HubRead   = "hub_alerts.read"
	HubManage = "hub_alerts.manage"
)

// ChannelAlerts ends the alert about a channel that does not deliver (S1-OUT-10).
type ChannelAlerts interface {
	ChannelClosed(ctx context.Context, tx *db.Tx, workspaceID *string, channelID, reason string) error
}

// Routes serves routes 44–49, 58 and their hub variants 60–65, 74.
type Routes struct {
	DB     *db.DB
	Access *access.Service
	Keys   *secrets.Keyring
	Sender *notify.Sender
	Quota  *quota.Service
	Clock  clock.Clock
	Alerts ChannelAlerts
}

var alertsManage = access.Permitted(workspaces.PermAlertsManage)

// Register adds the actions and mounts the routes.
func (a *Routes) Register(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "channel.list", Policy: access.Member, Workspace: true},
		{Name: "notification.list", Policy: access.Member, Workspace: true},
		{Name: "channel.manage", Policy: alertsManage, Workspace: true, Write: true},
		{Name: "channel.test", Policy: alertsManage, Workspace: true, Write: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	if err := a.Quota.Count("channels", workspaceChannels); err != nil {
		return err
	}
	ws := r.Workspace(root + "/w/{ws}")
	ws.Handle("GET /channels", access.Member, a.listChannels,
		httpx.Open("List notification channels, their secrets hidden", "limit", "cursor"))
	ws.Handle("POST /channels", alertsManage, a.createChannel)
	ws.Handle("GET /channels/{id}", access.Member, a.getChannel,
		httpx.Open("Read a notification channel, its secrets hidden"))
	ws.Handle("PATCH /channels/{id}", alertsManage, a.patchChannel)
	ws.Handle("DELETE /channels/{id}", alertsManage, a.deleteChannel)
	ws.Handle("POST /channels/{id}/test", alertsManage, a.testChannel)
	ws.Handle("GET /notifications", access.Member, a.listDeliveries,
		httpx.Open("List sent notifications, newest first", "incident", "channel", "event", "ok", "limit", "cursor"))
	hub := root + "/hub"
	r.Handle("GET "+hub+"/channels", access.Admin, a.listChannels)
	r.Handle("POST "+hub+"/channels", access.Admin, a.createChannel)
	r.Handle("GET "+hub+"/channels/{id}", access.Admin, a.getChannel)
	r.Handle("PATCH "+hub+"/channels/{id}", access.Admin, a.patchChannel)
	r.Handle("DELETE "+hub+"/channels/{id}", access.Admin, a.deleteChannel)
	r.Handle("POST "+hub+"/channels/{id}/test", access.Admin, a.testChannel)
	r.Handle("GET "+hub+"/notifications", access.Admin, a.listDeliveries)
	return nil
}

// scope is the workspace of a request, or the hub for /hub/ routes.
type scope struct {
	id       *string // nil for the hub
	target   string  // Require's workspace argument
	observer bool
	manage   string
	test     string
}

func scopeOf(ctx context.Context) scope {
	ws, role, ok := access.WorkspaceFrom(ctx)
	if !ok {
		return scope{manage: HubManage, test: HubManage}
	}
	// An API token without the right to manage alerts sees the addresses of channels masked, as an observer does.
	masked := role == "observer" || access.TokenFrom(ctx) != nil && !access.Allowed(ctx, workspaces.PermAlertsManage)
	return scope{id: &ws.ID, target: ws.ID, observer: masked, manage: "channel.manage", test: "channel.test"}
}

func (s scope) workspaceID() string {
	if s.id == nil {
		return ""
	}
	return *s.id
}

func fault(status int, code, message string) error {
	return &httpx.Error{Status: status, Code: code, Message: message}
}

func notFound() error { return fault(http.StatusNotFound, "not_found", "not found") }

func found(err error) error {
	if errors.Is(err, db.ErrNotFound) || errors.Is(err, notify.ErrChannelNotFound) {
		return notFound()
	}
	return err
}

func invalid(field, code, message string) error {
	return &httpx.Error{
		Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
		Fields: httpx.FieldErrors{field: {Code: code, Message: message}},
	}
}
