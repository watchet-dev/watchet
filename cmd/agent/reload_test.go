package main

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/module"
)

func TestS5_CONF_3_SIGHUPReload(t *testing.T) {
	registry := &module.Registry{}
	reloaded := make(chan string, 2)
	for _, name := range []string{"one", "two"} {
		if err := registry.Register(module.Module{Name: name, Reload: func(context.Context) error {
			reloaded <- name
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reload := make(chan os.Signal, 1)
	go watchReload(ctx, reload, registry)
	reload <- syscall.SIGHUP
	for _, want := range []string{"one", "two"} {
		select {
		case got := <-reloaded:
			if got != want {
				t.Fatalf("reloaded %s, want %s", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("reload function was not called")
		}
	}
	if ctx.Err() != nil {
		t.Fatal("reload stopped the agent")
	}
}
