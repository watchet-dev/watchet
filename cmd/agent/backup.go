package main

import (
	"errors"
	"os"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
)

func registerBackup(client *conn.Client, registry *agentcmd.Registry) error {
	options := backupOptions()
	info, err := os.Stat(options.Restic)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	options.Self, options.Search, options.Docker = self, os.Getenv("PATH"), backupDocker()
	options.HubSocket, options.AgentToken, options.ServerID, options.Clock = client.Socket, client.Token, client.ServerID, client.Clock
	return backup.New(options).Register(client.Modules, registry)
}
