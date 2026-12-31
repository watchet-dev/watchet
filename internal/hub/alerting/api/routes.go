// Package api serves the alert rule and incident routes for workspaces and the hub.
package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const root = "/api/watchet"

// Routes serves routes 50–57 and their hub variants 66–73.
type Routes struct {
	DB     *db.DB
	Access *access.Service
	Engine *alerting.Engine
	Clock  clock.Clock
}

var alertsManage = access.Permitted(workspaces.PermAlertsManage)

// Register adds the actions and mounts the routes.
func (a *Routes) Register(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "rule.list", Policy: access.Member, Workspace: true},
		{Name: "incident.list", Policy: access.Member, Workspace: true},
		{Name: "rule.manage", Policy: alertsManage, Workspace: true, Write: true},
		{Name: "incident.ack", Policy: access.Developer, Workspace: true, Write: true},
		{Name: "hub_alerts.read", Policy: access.Admin},
		{Name: "hub_alerts.manage", Policy: access.Admin, Write: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	ws := r.Workspace(root + "/w/{ws}")
	ws.Handle("GET /alert-rules", access.Member, a.listRules,
		httpx.Open("List alert rules", "limit", "cursor"))
	ws.Handle("POST /alert-rules", alertsManage, a.createRule,
		httpx.Open("Create an alert rule"))
	ws.Handle("GET /alert-rules/{id}", access.Member, a.getRule,
		httpx.Open("Read an alert rule"))
	ws.Handle("PATCH /alert-rules/{id}", alertsManage, a.patchRule,
		httpx.Open("Change an alert rule"))
	ws.Handle("DELETE /alert-rules/{id}", alertsManage, a.deleteRule,
		httpx.Open("Delete an alert rule"))
	ws.Handle("GET /incidents", access.Member, a.listIncidents,
		httpx.Open("List incidents", "state", "source_type", "source_id", "kind", "limit", "cursor"))
	ws.Handle("GET /incidents/{id}", access.Member, a.getIncident,
		httpx.Open("Read an incident"))
	ws.Handle("POST /incidents/{id}/ack", access.Developer, a.ackIncident,
		httpx.Open("Acknowledge an incident; asks for alerts.manage"))
	hub := root + "/hub"
	r.Handle("GET "+hub+"/alert-rules", access.Admin, a.listRules)
	r.Handle("POST "+hub+"/alert-rules", access.Admin, a.createRule)
	r.Handle("GET "+hub+"/alert-rules/{id}", access.Admin, a.getRule)
	r.Handle("PATCH "+hub+"/alert-rules/{id}", access.Admin, a.patchRule)
	r.Handle("DELETE "+hub+"/alert-rules/{id}", access.Admin, a.deleteRule)
	r.Handle("GET "+hub+"/incidents", access.Admin, a.listIncidents)
	r.Handle("GET "+hub+"/incidents/{id}", access.Admin, a.getIncident)
	r.Handle("POST "+hub+"/incidents/{id}/ack", access.Admin, a.ackIncident)
	return nil
}

type scope struct {
	id     *string
	target string
	manage string
	ack    string
}

func scopeOf(ctx context.Context) scope {
	ws, _, ok := access.WorkspaceFrom(ctx)
	if !ok {
		return scope{manage: "hub_alerts.manage", ack: "hub_alerts.manage"}
	}
	return scope{id: &ws.ID, target: ws.ID, manage: "rule.manage", ack: "incident.ack"}
}

func (s scope) hub() bool { return s.id == nil }

func (s scope) workspaceID() string {
	if s.id == nil {
		return ""
	}
	return *s.id
}

func fault(status int, code, message string) error {
	return &httpx.Error{Status: status, Code: code, Message: message}
}

func found(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return fault(http.StatusNotFound, "not_found", "not found")
	}
	return err
}

func invalid(field, code, message string) error {
	return &httpx.Error{
		Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
		Fields: httpx.FieldErrors{field: {Code: code, Message: message}},
	}
}

// one returns the single value of a query parameter; repeated or empty values are a bad request.
func one(query url.Values, name string) (string, bool, error) {
	values, ok := query[name]
	switch {
	case !ok:
		return "", false, nil
	case len(values) != 1 || values[0] == "":
		return "", false, fault(http.StatusBadRequest, "bad_request", "invalid filter "+name)
	}
	return values[0], true, nil
}
