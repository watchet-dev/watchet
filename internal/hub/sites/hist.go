package sites

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Latency histogram of an hour (S2-UP-5): bucket 0 holds 0 ms, bucket i ≥ 1 holds [1.1^(i−1), 1.1^i) ms.
const histBase = 1.1

var errHist = errors.New("sites: malformed latency histogram")

func bucketOf(ms int64) uint64 {
	if ms <= 0 {
		return 0
	}
	return 1 + uint64(math.Floor(math.Log(float64(ms))/math.Log(histBase)+1e-9))
}

func bucketValue(i int) int64 {
	if i == 0 {
		return 0
	}
	return int64(math.Round(math.Pow(histBase, float64(i)-0.5)))
}

// histOf encodes latencies as ascending uvarint (bucket, count) pairs; nil without latencies.
func histOf(latencies []int64) []byte {
	if len(latencies) == 0 {
		return nil
	}
	counts := map[uint64]uint64{}
	for _, ms := range latencies {
		counts[bucketOf(ms)]++
	}
	keys := make([]uint64, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]byte, 0, len(keys)*3)
	for _, k := range keys {
		out = binary.AppendUvarint(out, k)
		out = binary.AppendUvarint(out, counts[k])
	}
	return out
}

// histogram merges encoded hour histograms.
type histogram struct {
	counts []int64
	total  int64
}

func (h *histogram) merge(blob []byte) error {
	for len(blob) > 0 {
		bucket, n := binary.Uvarint(blob)
		if n <= 0 || bucket > 1000 {
			return errHist
		}
		count, m := binary.Uvarint(blob[n:])
		if m <= 0 || count > math.MaxInt32 {
			return errHist
		}
		blob = blob[n+m:]
		if int(bucket) >= len(h.counts) {
			h.counts = append(h.counts, make([]int64, int(bucket)+1-len(h.counts))...)
		}
		h.counts[bucket] += int64(count)
		h.total += int64(count)
	}
	return nil
}

// quantile returns the nearest-rank value for q in (0, 1], or nil for an empty histogram.
func (h *histogram) quantile(q float64) *int64 {
	if h.total == 0 {
		return nil
	}
	rank := max(1, int64(math.Ceil(q*float64(h.total))))
	var seen int64
	for i, c := range h.counts {
		seen += c
		if seen >= rank {
			v := bucketValue(i)
			return &v
		}
	}
	return nil
}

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
