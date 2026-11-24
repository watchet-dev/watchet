// Command watchet-agent is the agent binary.
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/watchet-dev/watchet/internal/version"
)

func main() {
	time.Local = time.UTC
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println("watchet-agent " + version.String())
		return
	}
	fmt.Fprintln(os.Stderr, "usage: watchet-agent version")
	os.Exit(2)
}
