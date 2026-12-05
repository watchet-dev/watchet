//go:build memtest

package memtest

import (
	"testing"
	"time"
)

func TestCombinedCountersAcrossRestart(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	check := combinedMeasurements{start: start, end: start.Add(time.Hour)}
	check.observe(combinedSample{at: start, process: 1, writes: 10, writeSeconds: 0.5, liveBusy: 2, free: 1000, size: 100}, false)
	check.observe(combinedSample{at: start.Add(10 * time.Second), process: 1, writes: 12, writeSeconds: 0.58, liveBusy: 3, free: 900, size: 110, queue: 40}, false)
	check.observe(combinedSample{at: start.Add(20 * time.Second), process: 2, writes: 1, writeSeconds: 0.30, liveBusy: 1, free: 850, size: 120, queue: 500}, true)
	check.observe(combinedSample{at: start.Add(30 * time.Second), process: 2, writes: 5, writeSeconds: 0.75, liveBusy: 2, free: 870, size: 140}, true)
	if check.busy != 3 || check.minFree != 850 || check.growth() != 40 || check.queue != 40 {
		t.Fatalf("bad measurement totals: %+v", check)
	}
	if got := check.maxMeanWrite(); got < 0.03999 || got > 0.04001 {
		t.Fatalf("mean write time = %g seconds, want 0.04", got)
	}
}
