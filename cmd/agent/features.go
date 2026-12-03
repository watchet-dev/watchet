//go:build !agenttest

package main

import (
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
)

func registerFeatures(*conn.Client, *agentcmd.Registry) error { return nil }
