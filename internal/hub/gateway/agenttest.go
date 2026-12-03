//go:build agents && agenttest

package gateway

import "context"

// HoldTestCommand stops at the commit boundary before delivery so an
// acceptance test can kill the hub with a connected agent and a pending row.
func (g *Gateway) HoldTestCommand(ctx context.Context, serverID, name string, args any, opt SendOpts) (string, error) {
	if g.liveSession(serverID) == nil {
		return "", ErrAgentOffline
	}
	command, err := g.newCommand(name, args, opt)
	if err != nil {
		return "", err
	}
	if err := g.enqueueCommand(ctx, serverID, command, opt.Check); err != nil {
		return "", err
	}
	return command.ID, nil
}
