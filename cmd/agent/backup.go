package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	"github.com/watchet-dev/watchet/internal/agent/backup/setup"
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/version"
)

func backupSetup(ctx context.Context, args []string, out io.Writer) int {
	options := backupOptions()
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(out, "cannot locate watchet-agent executable")
		return 1
	}
	options.Self, options.Search = self, os.Getenv("PATH")
	stdin, _ := os.Readlink("/proc/self/fd/0")
	terminal := strings.HasPrefix(stdin, "/dev/tty") || strings.HasPrefix(stdin, "/dev/pts/") || stdin == "/dev/console"
	return setup.Run(ctx, args, os.Stdin, setup.Options{
		Options: options, AgentVersion: version.Version, UID: os.Geteuid(), TestMode: setupTestMode(), Terminal: terminal,
		Out: out, Now: clock.Real().Now, HTTPClient: conn.HTTPClient, Docker: backupDocker(),
	})
}

func registerBackup(client *conn.Client, registry *agentcmd.Registry, caFile string) error {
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
	options.CAFile = caFile
	return backup.New(options).Register(client.Modules, registry)
}
