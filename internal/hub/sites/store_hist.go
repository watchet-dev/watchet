package sites

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const backfillBatch = 500

type histCandidate struct {
	ws, site string
	ts       int64
	checks   int
}

// histCursor is the last (site, hour) a backfill run looked at; hours that cannot be filled are not seen twice.
type histCursor struct {
	site string
	ts   int64
}

// backfillHists fills hist for up to backfillBatch hours after the cursor and from fromTS on whose scheduled raw
// checks are all kept. It returns the cursor for the next run and the number of candidate hours it looked at.
func backfillHists(ctx context.Context, tx *db.Tx, fromTS int64, after histCursor) (histCursor, int, error) {
	rows, err := collect(ctx, tx, `SELECT s.workspace_id,h.site_id,h.ts,h.checks
 FROM site_checks_1h h JOIN sites s ON s.id=h.site_id
 WHERE h.hist IS NULL AND h.checks>0 AND h.ts>=? AND (h.site_id,h.ts)>(?,?) ORDER BY h.site_id,h.ts LIMIT ?`,
		func(row scanner) (c histCandidate, err error) {
			err = row.Scan(&c.ws, &c.site, &c.ts, &c.checks)
			return c, err
		}, fromTS, after.site, after.ts, backfillBatch)
	if err != nil {
		return after, 0, err
	}
	for _, c := range rows {
		checks, err := readChecks(ctx, tx, c.ws, c.site, c.ts*1000, (c.ts+hourS)*1000)
		if err != nil {
			return after, 0, err
		}
		var latencies []int64
		for _, check := range checks {
			if check.Trigger == 0 {
				latencies = append(latencies, check.LatencyMS)
			}
		}
		if len(latencies) != c.checks {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE site_checks_1h SET hist=? WHERE site_id=? AND ts=?",
			histOf(latencies), c.site, c.ts); err != nil {
			return after, 0, err
		}
	}
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		after = histCursor{site: last.site, ts: last.ts}
	}
	return after, len(rows), nil
}
