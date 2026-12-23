//go:build hostproc && linux

package metrics

import (
	"os"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

func TestS3_COL_9_HostProc(t *testing.T) {
	c := clock.Real()
	r := NewCollector(os.DirFS("/"), c, nil, nil)
	r.Read(t.Context(), c.Now().Unix(), false, Filters{})
	if err := c.Sleep(t.Context(), 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	got := r.Read(t.Context(), c.Now().Unix(), true, Filters{})
	if got.CPU == nil || *got.CPU < 0 || *got.CPU > 100 || got.Mem == nil || got.Mem.Total == 0 ||
		got.Uptime == nil || *got.Uptime == 0 || got.Disks == nil || len(*got.Disks) == 0 {
		t.Fatal(sampleValues(got))
	}
}

func TestS3_COL_10_HostSensors(t *testing.T) {
	got := NewCollector(os.DirFS("/"), clock.Real(), nil, nil).Read(t.Context(), 100, true, Filters{}).Temps
	if got == nil {
		t.Fatal("the sensors were not listed")
	}
	for _, sensor := range *got {
		if sensor.Name == "" || sensor.C != nil && (*sensor.C < -40 || *sensor.C > 125) {
			t.Error(sensor)
		}
	}
}
