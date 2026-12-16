package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	if installed, err := backupInstalled(options); err != nil || !installed {
		return err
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

// backupInstalled reports whether --backup set this agent up: an executable restic and the secrets folder. An
// uninstall keeps restic but removes the folder, so a plain reinstall does not enable backups (S5-WIRE-3).
func backupInstalled(options backup.Options) (bool, error) {
	info, err := os.Stat(options.Restic)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return false, nil
	}
	// A folder this process cannot reach is another agent's install, not this one's.
	info, err = os.Stat(filepath.Join(options.Etc, "secrets"))
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return false, nil
	}
	return err == nil && info.IsDir(), err
}
