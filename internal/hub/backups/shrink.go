package backups

import (
	"context"
	"fmt"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	shrinkWindow   = 7
	shrinkMinimum  = 3
	shrinkAlertKey = "backup_shrunk"
)

// checkShrink sends backup_shrunk when a successful dump is under half the median of the job's last 7 earlier
// successful dumps (S14-SHR-2).
func (s *Service) checkShrink(ctx context.Context, tx *db.Tx, job scheduleJob, run Run) error {
	if run.DumpBytes == nil {
		return nil
	}
	enabled, earlier, err := shrinkBaseline(ctx, tx, job.job, run.ID, shrinkWindow)
	if err != nil || !enabled || len(earlier) < shrinkMinimum {
		return err
	}
	median := medianBytes(earlier)
	if float64(*run.DumpBytes) >= median/2 {
		return nil
	}
	event := jobEvent(job, shrinkAlertKey, fmt.Sprintf("Dump of %d bytes is under half the median of the last %d (%.0f bytes)",
		*run.DumpBytes, len(earlier), median))
	event.Severity = alerting.Warning
	event.At = tx.Now()
	return s.policy.alerts.Notify(ctx, tx, event)
}

// medianBytes is the median of sizes: the mean of the two middle values for an even count.
func medianBytes(sizes []int64) float64 {
	sorted := slices.Clone(sizes)
	slices.Sort(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return float64(sorted[middle])
	}
	return (float64(sorted[middle-1]) + float64(sorted[middle])) / 2
}
