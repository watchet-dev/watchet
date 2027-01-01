package app

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/mcpserver"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/version"
)

// mcpModule serves AI assistants (Stage 27).
type mcpModule struct{}

func (mcpModule) Name() string { return "mcp" }

func (mcpModule) Register(a *App, r *httpx.Router) error {
	mcpserver.Server{
		Hub: r, Clock: a.Clock, Version: version.Version,
		Workspace: func(ctx context.Context, id string) (workspaces.Workspace, error) {
			return workspaces.ByID(ctx, a.DB.Reader(), id)
		},
	}.Register(r)
	return nil
}

func (mcpModule) Start(context.Context) error { return nil }
func (mcpModule) Stop(context.Context) error  { return nil }
