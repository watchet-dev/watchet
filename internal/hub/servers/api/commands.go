package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

const (
	agentInfo      = "agent.info"
	maxCommandName = 64
)

// CommandStore reads records owned by the command dispatcher.
type CommandStore interface {
	ListCommands(ctx context.Context, workspace, server string, filter servers.CommandFilter, before int64, beforeID string, limit int) ([]servers.Command, error)
	GetCommand(ctx context.Context, q db.Querier, workspace, server, id string) (servers.Command, error)
}

func (a *Routes) listCommands(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	id := r.PathValue("id")
	if err := a.requireServer(ctx, a.DB.Reader(), ws.ID, id); err != nil {
		return found(err)
	}
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	state := r.URL.Query().Get("state")
	switch state {
	case "", "pending", "sent", "acked", "done", "failed", "outcome_unknown":
	default:
		return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid command state"}
	}
	name := r.URL.Query().Get("name")
	if len(name) > maxCommandName {
		return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid command name"}
	}
	var created int64
	var before string
	if page.HasCursor() {
		if err := page.DecodeCursor(&created, &before); err != nil {
			return err
		}
		if before == "" {
			return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid command cursor"}
		}
	}
	items, err := a.Commands.ListCommands(ctx, ws.ID, id, servers.CommandFilter{State: state, Name: name}, created, before, page.Limit+1)
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, items, func(c servers.Command) []any { return []any{c.Created, c.ID} })
}

type commandBody struct {
	Name string                     `json:"name"`
	Args map[string]json.RawMessage `json:"args"`
}

func (b commandBody) Validate() httpx.FieldErrors {
	if b.Name != agentInfo && b.Name != "agent.update" {
		return httpx.FieldErrors{"name": {Code: "not_allowed", Message: "only agent.info and agent.update are allowed"}}
	}
	if len(b.Args) != 0 {
		return httpx.FieldErrors{"args": {Code: "not_allowed", Message: "command takes no arguments"}}
	}
	return nil
}

func (a *Routes) runCommand(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	id := r.PathValue("id")
	if err := a.requireServer(ctx, a.DB.Reader(), ws.ID, id); err != nil {
		return found(err)
	}
	if ok, wait := a.commandLimit.Allow(user.ID); !ok {
		return auth.RateLimited{RetryAfter: wait}
	}
	body, err := httpx.Decode[commandBody](r)
	if err != nil {
		return err
	}

	check := func(ctx context.Context, tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, command, ws.ID); err != nil {
			return err
		}
		return a.requireServer(ctx, tx, ws.ID, id)
	}
	var commandID string
	if body.Name == agentInfo {
		commandID, err = a.CallInfo(ctx, id, check)
	}
	if err != nil {
		if commandID != "" && errors.Is(err, context.DeadlineExceeded) {
			return &httpx.Error{
				Status: http.StatusGatewayTimeout, Code: "agent_timeout", Message: "agent timed out",
				AgentTimeout: &httpx.AgentTimeoutDetails{CommandID: commandID},
			}
		}
		return found(err)
	}

	var item servers.Command
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if body.Name == "agent.update" {
			if err := check(ctx, tx); err != nil {
				return err
			}
			if a.ReleaseVersion == "" {
				return &httpx.Error{Status: http.StatusConflict, Code: "update_disabled", Message: "remote agent updates are disabled"}
			}
			commandID, err = a.Update(ctx, tx, id)
			if err != nil {
				return err
			}
		}
		item, err = a.Commands.GetCommand(ctx, tx, ws.ID, id, commandID)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			WorkspaceID: &ws.ID, Action: command, TargetType: "server", TargetID: id,
			Meta: struct {
				Name      string `json:"name"`
				CommandID string `json:"command_id"`
			}{Name: item.Name, CommandID: item.ID},
		})
	}); err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, item)
}

func (a *Routes) requireServer(ctx context.Context, q db.Querier, workspace, server string) error {
	exists, err := a.Servers.Exists(ctx, q, workspace, server)
	if err == nil && !exists {
		return db.ErrNotFound
	}
	return err
}
