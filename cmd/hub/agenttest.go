//go:build agents && agenttest

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func init() { app.AddModule(new(agentTestModule)) }

type agentTestModule struct{ app *app.App }

func (*agentTestModule) Name() string                { return "agenttest" }
func (*agentTestModule) Start(context.Context) error { return nil }
func (*agentTestModule) Stop(context.Context) error  { return nil }

func (m *agentTestModule) Register(a *app.App, r *httpx.Router) error {
	m.app = a
	r.Workspace("/api/watchet/w/{ws}").Handle("POST /servers/{id}/test-commands", access.Developer, m.dispatch)
	return nil
}

type agentTestCommand struct {
	Name         string                     `json:"name"`
	Args         map[string]json.RawMessage `json:"args"`
	Redeliver    bool                       `json:"redeliver"`
	UntilMS      int64                      `json:"until_ms"`
	HoldDelivery bool                       `json:"hold_delivery"`
}

func (b agentTestCommand) Validate() httpx.FieldErrors {
	if b.Name != "test.once" && b.Name != "test.sleep" {
		return httpx.FieldErrors{"name": {Code: "not_allowed", Message: "unknown fixture command"}}
	}
	if b.HoldDelivery && (b.Redeliver || b.UntilMS != 0) {
		return httpx.FieldErrors{"hold_delivery": {Code: "not_allowed", Message: "only non-redeliver commands may be held"}}
	}
	return nil
}

func (m *agentTestModule) dispatch(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[agentTestCommand](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	server := r.PathValue("id")
	checkServer := func(ctx context.Context, q db.Querier) error {
		ok, err := m.app.Servers.Exists(ctx, q, ws.ID, server)
		if err == nil && !ok {
			return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
		}
		return err
	}
	if err := checkServer(ctx, m.app.DB.Reader()); err != nil {
		return err
	}
	opts := gateway.SendOpts{Redeliver: b.Redeliver, Check: func(ctx context.Context, tx *db.Tx) error {
		if err := m.app.Access.Require(ctx, tx, "server.command", ws.ID); err != nil {
			return err
		}
		return checkServer(ctx, tx)
	}}
	if b.UntilMS != 0 {
		opts.Until = time.UnixMilli(b.UntilMS)
	}
	var id string
	if b.HoldDelivery {
		id, err = m.app.Gateway.HoldTestCommand(ctx, server, b.Name, b.Args, opts)
	} else {
		id, err = m.app.Gateway.Send(ctx, server, b.Name, b.Args, opts)
	}
	switch {
	case errors.Is(err, gateway.ErrAgentOffline):
		return &httpx.Error{Status: http.StatusServiceUnavailable, Code: "agent_offline", Message: "agent offline"}
	case errors.Is(err, gateway.ErrInvalidCommand):
		return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid command"}
	case err != nil:
		return err
	}
	return httpx.JSON(w, http.StatusCreated, struct {
		ID string `json:"id"`
	}{id})
}
