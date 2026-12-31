package reports

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// SkipRestored moves the reports that fell due before a restore to their next period and names them. The replaced
// database may have sent them, and a second copy built from older figures would confuse whoever gets it (S21-SCH-8).
func SkipRestored(ctx context.Context, tx *db.Tx, out io.Writer) error {
	// The backup may come from a version without reports.
	if known, err := db.HasTable(ctx, tx, "report_schedules"); err != nil || !known {
		return err
	}
	due, err := dueSchedules(ctx, tx, tx.Now().UnixMilli())
	if err != nil || len(due) == 0 {
		return err
	}
	if _, err := fmt.Fprintln(out, "Uptime reports skipped, since they may have gone out before the restore. Send now on the Reports page sends one again:"); err != nil {
		return err
	}
	for _, sc := range due {
		loc, err := time.LoadLocation(sc.TimeZone)
		if err != nil {
			return err
		}
		now := tx.Now().In(loc)
		if err := setNext(ctx, tx, sc.ID, nextSending(sc.Period, sc.Hour, now).UnixMilli()); err != nil {
			return err
		}
		_, workspace, err := workspaceNames(ctx, tx, sc.workspace)
		if err != nil {
			return err
		}
		period := LastPeriod(sc.Period, now)
		if _, err := fmt.Fprintf(out, "  %s (workspace %s): %s to %s\n", sc.Name, workspace,
			period.From.Format(time.DateOnly), period.last().Format(time.DateOnly)); err != nil {
			return err
		}
	}
	return nil
}
