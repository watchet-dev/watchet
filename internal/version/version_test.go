package version

import (
	"runtime"
	"strings"
	"testing"
)

func TestString(t *testing.T) {
	t.Parallel()
	if got := String(); !strings.Contains(got, " (commit "+Commit+", built "+Date+", "+runtime.Version()+")") {
		t.Fatalf("version line = %q", got)
	}
}
