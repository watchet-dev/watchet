package hostmetrics

import (
	"testing"
	"time"
)

func TestS3_ING_2_AdmissionBoundaries(t *testing.T) {
	t.Parallel()
	now := time.Unix(1800230417, 750000000)
	for _, test := range []struct {
		rawHours  int
		pruned    int64
		wantFloor int64
	}{
		{2, 0, 1800223260},
		{24, 0, 1800144060},
		{720, 0, 1800144060},
		{720, 1800223200, 1800223200},
		{2, 1800223200, 1800223260},
		{2, 1800223320, 1800223320},
		{24, 1800230418, 1800144060}, // pruned while the hub's clock ran ahead
	} {
		window := newAdmissionWindow(now, test.rawHours, test.pruned)
		if window.floor != test.wantFloor || window.allows(test.wantFloor-1) || !window.allows(test.wantFloor) {
			t.Fatalf("retention %d, pruned before %d: %+v", test.rawHours, test.pruned, window)
		}
		if !window.allows(now.Unix()+300) || window.allows(now.Unix()+301) {
			t.Fatalf("future boundary: %+v", window)
		}
	}
}
