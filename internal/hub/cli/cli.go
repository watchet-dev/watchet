// Package cli implements local watchet administration commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/redact"
	"github.com/watchet-dev/watchet/internal/version"
)

var errUsage = errors.New("invalid command or arguments")

type command struct {
	cfg    app.Config
	input  io.Reader
	output io.Writer
	log    *slog.Logger
	clock  clock.Clock
}

// Run executes one CLI command and returns its process status.
func Run(ctx context.Context, args []string, env func(string) (string, bool), in io.Reader, out, errOut io.Writer) int {
	cfgArgs, rest, err := splitConfig(args)
	if err == nil && len(rest) == 0 {
		err = errUsage
	}
	if err != nil {
		return report(errOut, err, 2)
	}
	cfg, err := app.LoadConfig(cfgArgs, env)
	if err != nil {
		return report(errOut, err, 2)
	}
	c := command{cfg: cfg, input: in, output: out, log: slog.New(slog.DiscardHandler), clock: clock.Real()}
	switch rest[0] {
	case "version":
		if len(rest) != 1 {
			err = errUsage
			break
		}
		_, err = fmt.Fprintln(out, "watchet "+version.String())
	case "healthcheck":
		if len(rest) != 1 {
			err = errUsage
			break
		}
		err = c.healthcheck(ctx)
	case "user":
		err = c.user(ctx, rest[1:])
	case "key":
		err = c.key(ctx, rest[1:])
	case "backup":
		err = c.backup(ctx, rest[1:])
	case "dumps":
		err = c.dumps(ctx, rest[1:])
	default:
		err = errUsage
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		return report(errOut, err, 2)
	default:
		return report(errOut, err, 1)
	}
}

func report(out io.Writer, err error, status int) int {
	_, _ = fmt.Fprintln(out, redact.String(err.Error()))
	if errors.Is(err, errUsage) {
		_, _ = fmt.Fprintln(out, "usage: watchet serve|user|backup|dumps|key|healthcheck|version")
	}
	return status
}

func splitConfig(args []string) (config, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, _, inline := strings.Cut(arg, "=")
		switch name {
		case "--dir", "--http", "--public-url", "--machine-url", "--log-level", "--log-format":
			config = append(config, arg)
			if !inline {
				if i+1 == len(args) || strings.HasPrefix(args[i+1], "--") {
					return nil, nil, errUsage
				}
				i++
				config = append(config, args[i])
			}
		case "--dev":
			config = append(config, arg)
		default:
			rest = append(rest, arg)
		}
	}
	return config, rest, nil
}

func (c command) path() string { return filepath.Join(c.cfg.DataDir, "watchet.db") }

func (c command) writer(ctx context.Context, fn func(*db.DB) error) (err error) {
	if _, err := os.Stat(c.path()); err != nil {
		return err
	}
	d, err := db.Open(ctx, db.Options{Path: c.path(), Clock: c.clock, Log: c.log, MinFreeBytes: c.cfg.MinFreeMB << 20, NoCheckpointOnClose: true})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, d.Close(context.WithoutCancel(ctx))) }()
	return fn(d)
}

func (c command) maintenance(exclusive bool, fn func() error) (err error) {
	if exclusive {
		hub, err := db.LockDataDir(c.cfg.DataDir)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, hub.Close()) }()
	}
	lock, err := db.LockMaintenance(c.cfg.DataDir, exclusive)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	return fn()
}
