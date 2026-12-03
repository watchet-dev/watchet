//go:build agenttest

package main

import (
	"context"
	"encoding/json"
	"os"
	"time"

	agentcmd "github.com/watchet-dev/watchet/internal/agent/cmd"
	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/agent/spool"
)

func registerFeatures(client *conn.Client, registry *agentcmd.Registry) error {
	if err := client.Modules.Register(module.Module{Name: "test", ApplyConfig: func(raw json.RawMessage) error {
		var args struct{ File string }
		if json.Unmarshal(raw, &args) != nil || args.File == "" {
			return agentcmd.BadArgs("test config requires file")
		}
		return spool.WriteAtomic(args.File, raw, time.Time{})
	}}); err != nil {
		return err
	}
	if err := registry.Register("test.sleep", agentcmd.Spec{Recovery: agentcmd.Rerun, Run: func(ctx context.Context, raw json.RawMessage, progress func(any)) (any, error) {
		var args struct{ S int }
		if json.Unmarshal(raw, &args) != nil || args.S < 1 || args.S > 86400 {
			return nil, agentcmd.BadArgs("expected s between 1 and 86400")
		}
		for n := 1; n <= args.S; n++ {
			if err := client.Clock.Sleep(ctx, time.Second); err != nil {
				return nil, err
			}
			progress(map[string]int{"elapsed_s": n})
		}
		return struct{}{}, nil
	}}); err != nil {
		return err
	}
	return registry.Register("test.once", agentcmd.Spec{Recovery: agentcmd.Fail, Run: once})
}

func once(ctx context.Context, raw json.RawMessage, _ func(any)) (any, error) {
	var args struct{ File string }
	if json.Unmarshal(raw, &args) != nil || args.File == "" {
		return nil, agentcmd.BadArgs("expected file")
	}
	file, err := os.OpenFile(args.File, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.WriteString("started\n"); err != nil {
		return nil, err
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	<-ctx.Done()
	return nil, ctx.Err()
}
