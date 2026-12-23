package sites

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func near(got *int64, want int64) bool {
	return got != nil && math.Abs(float64(*got-want)) <= 0.05*float64(want)+0.5
}

func exactRank(sorted []int64, q float64) int64 {
	return sorted[int(math.Ceil(q*float64(len(sorted))))-1]
}

func TestS2_UP_5_HistogramPercentilesWithinFivePercent(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	latencies := make([]int64, 5000)
	for i := range latencies {
		latencies[i] = int64(math.Exp(r.Float64()*math.Log(60000))) + r.Int64N(3)
	}
	var h histogram
	if err := h.merge(histOf(latencies)); err != nil {
		t.Fatal(err)
	}
	sorted := slices.Sorted(slices.Values(latencies))
	for _, q := range []float64{0.5, 0.95, 0.99} {
		want, got := exactRank(sorted, q), h.quantile(q)
		if !near(got, want) {
			t.Fatalf("q%.2f = %d, exact %d", q, *got, want)
		}
	}
	if histOf(nil) != nil || histOf([]int64{0, 0})[0] != 0 {
		t.Fatal("empty histogram must be nil and 0 ms goes to bucket 0")
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	hour := summarizeHour(start, start.Add(time.Hour), 0, nil, []Check{
		{TSMS: start.UnixMilli(), IntervalS: 30, LatencyMS: 40},
		{TSMS: start.UnixMilli() + 1, IntervalS: 30, LatencyMS: 999, Trigger: 1},
	}, nil)
	var one histogram
	if err := one.merge(hour.Hist); err != nil || one.total != 1 || !near(one.quantile(0.5), 40) {
		t.Fatalf("hour histogram = %+v, %v", one, err)
	}
}

func TestS2_UP_6_WindowLatency(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(2 * time.Hour)
	withHist := Hour{TS: start.Unix(), Checks: 3, AvgMS: 20, Hist: histOf([]int64{10, 20, 30})}
	old := Hour{TS: start.Add(time.Hour).Unix(), Checks: 2, AvgMS: 100}
	out := summarizeUptime([]Hour{withHist, old}, now, 1)
	got := out.Latency["h24"]
	if got == nil || got.AvgMS != 52 || got.Coverage != 0.6 || !near(got.P50MS, 20) ||
		!near(got.P95MS, 30) || !near(got.P99MS, 30) {
		t.Fatalf("h24 latency = %+v", got)
	}
	none := summarizeUptime([]Hour{{TS: start.Unix()}}, now, 1)
	if none.Latency["d90"] != nil {
		t.Fatalf("a window without checks = %+v", none.Latency["d90"])
	}
	noHist := summarizeUptime([]Hour{old}, now, 1).Latency["h24"]
	if noHist == nil || noHist.AvgMS != 100 || noHist.P50MS != nil || noHist.Coverage != 0 {
		t.Fatalf("window without histograms = %+v", noHist)
	}
}

func TestS2_UP_7_BackfillsHistogramsWhileRawChecksRemain(t *testing.T) {
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	full := writer.clock.Now().Truncate(time.Hour).Add(-2 * time.Hour)
	pruned := full.Add(time.Hour)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for i, ms := range []int64{10, 30} {
			check := Check{TSMS: full.UnixMilli() + int64(i)*1000, IntervalS: 30, OK: true, LatencyMS: ms}
			if err := insertCheck(ctx, tx, "one", "site", check); err != nil {
				return err
			}
		}
		if err := insertCheck(ctx, tx, "one", "site", Check{TSMS: pruned.UnixMilli(), IntervalS: 30, OK: true, LatencyMS: 5}); err != nil {
			return err
		}
		if err := putHour(ctx, tx, "one", "site", Hour{TS: full.Unix(), Checks: 2, AvgMS: 20}); err != nil {
			return err
		}
		if err := putHour(ctx, tx, "one", "site", Hour{TS: pruned.Unix(), Checks: 4, AvgMS: 5}); err != nil {
			return err
		}
		_, n, err := backfillHists(ctx, tx, full.Unix(), histCursor{})
		if n != 2 {
			t.Errorf("candidates = %d, want 2", n)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	hours, err := readHours(ctx, d.Reader(), "one", "site", full.Unix(), pruned.Unix()+1)
	if err != nil {
		t.Fatal(err)
	}
	var h histogram
	if len(hours) != 2 || h.merge(hours[0].Hist) != nil || h.total != 2 || !near(h.quantile(1), 30) || hours[1].Hist != nil {
		t.Fatalf("hours after backfill = %+v", hours)
	}
}

func TestS2_UP_8_UptimeCachedForFiveMinutes(t *testing.T) {
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	c := writer.clock.(*clock.Fake)
	s := &Service{db: d, clock: c}
	first, err := s.SiteUptime(ctx, "one", "site", 1)
	if err != nil {
		t.Fatal(err)
	}
	stamp := c.Now().UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := appendStatus(ctx, tx, "one", "site", up); err != nil {
			return err
		}
		return insertCheck(ctx, tx, "one", "site", Check{TSMS: stamp, IntervalS: 30, OK: true, LatencyMS: 7})
	}); err != nil {
		t.Fatal(err)
	}
	c.Advance(4 * time.Minute)
	cached, err := s.SiteUptime(ctx, "one", "site", 1)
	if err != nil || cached.Latency["h24"] != first.Latency["h24"] {
		t.Fatalf("within 5 minutes = %+v, %v", cached.Latency["h24"], err)
	}
	c.Advance(2 * time.Minute)
	fresh, err := s.SiteUptime(ctx, "one", "site", 1)
	if err != nil || fresh.Latency["h24"] == nil || fresh.Latency["h24"].AvgMS != 7 {
		t.Fatalf("after 5 minutes = %+v, %v", fresh.Latency["h24"], err)
	}
	if _, err := s.SiteUptime(ctx, "one", "missing", 1); err == nil {
		t.Fatal("a missing site must not come from the cache")
	}
}

func TestS2_UP_9_SummaryRowAverageLatency(t *testing.T) {
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	stamp := writer.clock.Now().UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := appendStatus(ctx, tx, "one", "site", up); err != nil {
			return err
		}
		for i, ms := range []int64{100, 300} {
			if err := insertCheck(ctx, tx, "one", "site", Check{TSMS: stamp + int64(i), IntervalS: 30, OK: true, LatencyMS: ms}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	writer.clock.(*clock.Fake).Advance(time.Minute)
	s := &Service{db: d, clock: writer.clock}
	got, err := s.SiteSummary(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	row := got.(siteSummary).Rows[0]
	if row.AvgMS24H == nil || *row.AvgMS24H != 200 || row.Uptime24H == nil {
		t.Fatalf("summary row = %+v", row)
	}
}
