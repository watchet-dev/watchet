//go:build agenttest

package enroll

import (
	"context"
	"os"
)

// RunFixture exercises enrollment under the fixture runner's user.
func RunFixture(ctx context.Context, origin, code, caFile, dir string) error {
	return enroll(ctx, origin, code, caFile, dir, os.Getuid(), os.Getgid())
}
