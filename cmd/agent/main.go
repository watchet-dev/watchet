// Command watchet-agent is the agent binary.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/update"

	"github.com/watchet-dev/watchet/internal/agent/backup"
	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/config"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/enroll"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/redact"
	"github.com/watchet-dev/watchet/internal/version"
)

func main() {
	time.Local = time.UTC
	tune(func(n int64) { debug.SetMemoryLimit(n) }, func(n int) { debug.SetGCPercent(n) })
	slog.SetDefault(slog.New(redact.NewHandler(slog.NewTextHandler(os.Stderr, nil))))
	os.Exit(entry())
}

func entry() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return execute(ctx, os.Args[1:], os.Stdout, os.Stderr)
}

func tune(setLimit func(int64), setGC func(int)) {
	if os.Getenv("GOMEMLIMIT") == "" {
		setLimit(18 << 20)
	}
	if os.Getenv("GOGC") == "" {
		setGC(50)
	}
}

func execute(ctx context.Context, args []string, out, errOut io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "apply-update":
			u := update.New(config.DefaultDataDir, version.Version)
			if err := u.Apply(ctx); err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
			return 0
		case "version":
			if len(args) == 1 {
				fmt.Fprintln(out, "watchet-agent "+version.String())
				return 0
			}
		case "run":
			cfg, err := config.Parse(args[1:], os.Getenv)
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 2
			}
			httpClient, err := conn.HTTPClient(cfg.CAFile)
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 2
			}
			redact.Secret(cfg.Token)
			hostname, _ := os.Hostname()
			client := &conn.Client{
				Socket: cfg.Socket, Token: cfg.Token, HTTP: httpClient, Clock: clock.Real(),
				Hello:   conn.Hello(version.Version, hostname, runtime.GOOS, runtime.GOARCH, runtime.NumCPU()),
				Modules: &module.Registry{},
			}
			if err := registerMetrics(client, cfg); err != nil {
				fmt.Fprintln(errOut, redact.String(err.Error()))
				return 1
			}
			registry := &agentcmd.Registry{}
			u := update.New(cfg.DataDir, version.Version)
			if err := registry.Register("agent.update", agentcmd.Spec{Recovery: agentcmd.Rerun, Queue: "update", Run: func(ctx context.Context, args json.RawMessage, progress func(any)) (any, error) {
				target := update.Target(args)
				if agentcmd.Recovered(ctx) {
					if err := u.Confirm(ctx, target, client.WaitOnline); err != nil {
						return nil, err
					}
					return map[string]string{"version": target}, nil
				}
				if u.Origin == "" {
					return nil, errors.New("agent release repository is not configured")
				}
				if os.Getenv("WATCHET_SYSTEMD_UPDATE") != "1" || cfg.DataDir != config.DefaultDataDir {
					return nil, errors.New("reinstall the systemd agent to enable updates")
				}
				if err := u.Stage(ctx, args, progress); err != nil {
					return nil, err
				}
				progress(map[string]string{"phase": "restarting"})
				// Leave the journal entry unfinished for recovery after Restart=always.
				_ = client.Clock.Sleep(ctx, 250*time.Millisecond)
				os.Exit(0)
				return nil, nil
			}}); err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
			if err := registerBackup(client, registry); err != nil {
				fmt.Fprintln(errOut, redact.String(err.Error()))
				return 1
			}
			if err := registerFeatures(client, registry); err != nil {
				fmt.Fprintln(errOut, redact.String(err.Error()))
				return 1
			}
			reload := make(chan os.Signal, 1)
			signal.Notify(reload, syscall.SIGHUP)
			defer signal.Stop(reload)
			if err := agentcmd.Start(ctx, client, cfg.DataDir, registry); err != nil {
				fmt.Fprintln(errOut, redact.String(err.Error()))
				return 1
			}
			reloadCtx, cancelReload := context.WithCancel(ctx)
			defer cancelReload()
			go watchReload(reloadCtx, reload, client.Modules)
			client.Run(ctx)
			return 0
		case "enroll":
			flags := flag.NewFlagSet("enroll", flag.ContinueOnError)
			flags.SetOutput(io.Discard)
			hub := flags.String("hub-url", "", "")
			code := flags.String("code", "", "")
			dir := flags.String("config-dir", enroll.DefaultDir, "")
			if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || *hub == "" || *code == "" || *dir == "" {
				fmt.Fprintln(errOut, "usage: watchet-agent enroll --hub-url URL --code CODE [--config-dir DIR]")
				return 2
			}
			redact.Secret(*code)
			if err := runEnrollment(ctx, *hub, *code, *dir); err != nil {
				fmt.Fprintln(errOut, redact.String(err.Error()))
				return 1
			}
			return 0
		case "uninstall":
			if len(args) == 1 {
				if err := uninstall(ctx); err != nil {
					fmt.Fprintln(errOut, redact.String(err.Error()))
					return 1
				}
				return 0
			}
		case "dump-check":
			return backup.DumpCheck(ctx, args[1:], os.Getenv("PATH"), out, errOut)
		case "docker-exec":
			return backup.DockerExec(ctx, args[1:], backupDocker(), os.Getenv, out, errOut)
		case "backup":
			return backupSetup(ctx, args[1:], out)
		}
	}
	fmt.Fprintln(errOut, "usage: watchet-agent run | enroll | uninstall | version | backup setup | backup password | dump-check | docker-exec")
	return 2
}

func watchReload(ctx context.Context, requests <-chan os.Signal, registry *module.Registry) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-requests:
			registry.Reload(ctx)
		}
	}
}
