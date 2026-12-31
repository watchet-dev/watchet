package sites

import "testing"

func TestS2_UP_3_S21_BLK_3_DowntimeNeverReadsAs100(t *testing.T) {
	t.Parallel()
	const day = 86400
	for _, tt := range []struct {
		name           string
		down, known    int64
		share, percent float64
	}{
		{"no downtime", 0, day, 1, 100},
		{"five minutes in 90 days", 300, 90 * day, 0.9999, 99.99},
		{"a second in a year", 1, 366 * day, 0.9999, 99.99},
		{"no noise of a float", 7100, 10000, 0.29, 29},
		{"nothing but downtime", day, day, 0, 0},
	} {
		totals := uptimeTotals{down: tt.down, known: tt.known}
		if share, percent := totals.pct(), UptimePercent(tt.down, tt.known); *share != tt.share || *percent != tt.percent {
			t.Errorf("%s: share %v and %v percent, want %v and %v", tt.name, *share, *percent, tt.share, tt.percent)
		}
	}
	if (uptimeTotals{}).pct() != nil || UptimePercent(0, 0) != nil || percent(nil) != nil {
		t.Error("a site without data has an uptime")
	}
}
