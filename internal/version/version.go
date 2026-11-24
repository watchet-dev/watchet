// Package version describes the current build of watchet.
package version

import (
	"fmt"
	"runtime"
)

// The build sets these values with linker flags.
var (
	Version = "dev"
	Commit  = "unknown"
	Date    = "unknown"
)

// String returns the build details shared by both binaries.
func String() string {
	return fmt.Sprintf("%s (commit %s, built %s, %s)", Version, Commit, Date, runtime.Version())
}
