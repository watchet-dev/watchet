package sites

import "testing"

func TestS21_BLK_3_DowntimeNeverReadsAs100(t *testing.T) {
	t.Parallel()
	full, some := 1.0, 0.9972
	clean, bad := []UptimeDay{{Pct: &full}, {}}, []UptimeDay{{Pct: &full}, {Pct: &some}}
	for _, tt := range []struct {
		name  string
		share *float64
		days  []UptimeDay
		want  *float64
	}{
		{"no data", nil, bad, nil}, {"no downtime", &full, clean, &full}, {"already below", &some, bad, &some},
	} {
		if got := honest(tt.share, tt.days); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	if got := honest(&full, bad); got == nil || *got != 0.9999 {
		t.Errorf("four minutes down in 90 days: %v, want 0.9999", got)
	}
}
