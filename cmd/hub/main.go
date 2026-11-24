// Command watchet runs the hub and its administration commands.
package main

import (
	"fmt"
	"io"
	"os"
	"time"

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
		case "serve", "user", "backup", "key", "healthcheck":
			_, _ = fmt.Fprintln(errOut, "not implemented")
			return 2
		}
	}
	_, _ = fmt.Fprintln(errOut, "usage: watchet serve|user|backup|key|healthcheck|version")
	return 2
}
