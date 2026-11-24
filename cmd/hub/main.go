// Command watchet runs the hub and its administration commands.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // Embed the database used to validate timezone names.

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/version"
)

func main() {
	time.Local = time.UTC
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, errOut io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "version":
			_, _ = fmt.Fprintln(out, "watchet "+version.String())
			return 0
		case "serve":
			return serve(args[1:], out)
		case "user", "backup", "key", "healthcheck":
			_, _ = fmt.Fprintln(errOut, "not implemented")
			return 2
		}
	}
	_, _ = fmt.Fprintln(errOut, "usage: watchet serve|user|backup|key|healthcheck|version")
	return 2
}

func serve(args []string, out io.Writer) int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-signals:
			cancel()
		case <-done:
			return
		}
		select {
		case <-signals:
			os.Exit(1)
		case <-done:
		}
	}()
	return app.Run(ctx, args, os.LookupEnv, os.Environ(), out)
}
