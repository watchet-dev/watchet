//go:build egresstest

package sites

import (
	"fmt"
	"io"

	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

// TestMetrics emits timing samples for the tagged memory profile.
func TestMetrics(s *Service, w io.Writer) {
	fmt.Fprintf(w, "watchet_test_check_start_spacing_seconds_min %g\n", schedule.TestStartSpacing(s.scheduler).Seconds())
}
