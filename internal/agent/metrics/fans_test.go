package metrics

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

func TestS25_FAN_1_HungFan(t *testing.T) {
	tree := &hungFS{MapFS: hwmonTree(map[string]map[string]string{
		"a/hwmon0": {"name": "cpu_thermal", "temp1_input": "50000", "fan1_input": "900"},
	}), file: "sys/class/hwmon/hwmon0/fan1_input", release: make(chan struct{})}
	defer close(tree.release)
	c := clock.NewFake(time.Unix(100, 0))
	reader := NewCollector(tree, c, nil, nil)
	// The first tick waits for the fan until its time is over, the next ones leave the fan out at once.
	for tick := range 3 {
		done := make(chan Sample, 1)
		go func() { done <- reader.Read(t.Context(), 100+int64(tick), true, Filters{}) }()
		if tick == 0 {
			for c.Waiters() == 0 || tree.blocked.Load() == 0 {
				time.Sleep(time.Millisecond)
			}
			c.Advance(2 * time.Second)
		}
		select {
		case got := <-done:
			if len(*got.Fans) != 0 || tick > 0 && !reflect.DeepEqual(*got.Temps, []Temp{{"CPU", "cpu", celsius(50)}}) {
				t.Fatalf("tick %d: fans %+v, temperatures %+v", tick, *got.Fans, *got.Temps)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("tick %d blocked by a hung fan", tick)
		}
	}
}

func TestS25_FAN_1_FansOfTheChips(t *testing.T) {
	rpm := func(v int64) *int64 { return &v }
	tree := hwmonTree(map[string]map[string]string{
		"platform/cooling_fan/hwmon/hwmon4": {"name": "pwmfan", "fan1_input": "3276"},
		"platform/nct6775.656/hwmon/hwmon2": {
			"name": "nct6798", "temp1_input": "31000", "fan1_input": "0", "fan2_input": "1210", "fan7_input": "n/a", "fan2_min": "300",
		},
		"platform/dell_smm/hwmon/hwmon3": {
			"name": "dell_smm", "fan1_input": "2200", "fan1_label": "Processor Fan", "fan2_input": "200000", "fan2_label": "Processor Fan",
		},
		"usb2/hwmon/hwmon0":          {"name": "corsaircpro", "fan1_input": "700"},
		"usb1/hwmon/hwmon9":          {"name": "corsaircpro", "fan1_input": "900"},
		"pci0000:00/gpu/hwmon/hwmon": {"name": "amdgpu", "fan1_input": "1500"},
		"b/hwmon6":                   {"name": strings.Repeat("é", 40), "fan1_input": "5", "fan2_input": "6"},
	})
	want := []Fan{
		{"corsaircpro", rpm(900)},
		{"corsaircpro (2)", rpm(700)},
		{"dell_smm Processor Fan", rpm(2200)},
		{"dell_smm fan2", nil},
		{"nct6798 fan1", rpm(0)},
		{"nct6798 fan2", rpm(1210)},
		{"nct6798 fan7", nil},
		{"pwmfan", rpm(3276)},
		{strings.Repeat("é", 29) + " fan2", rpm(6)},
		{strings.Repeat("é", 32), rpm(5)},
	}
	for _, disks := range []bool{true, false} {
		got := NewCollector(tree, clock.NewFake(time.Unix(100, 0)), nil, nil).Read(t.Context(), 100, disks, Filters{})
		if got.Fans == nil || !reflect.DeepEqual(*got.Fans, want) {
			t.Errorf("fans = %+v", got.Fans)
		}
		if temps := []Temp{{"nct6798", "other", celsius(31)}}; !reflect.DeepEqual(*got.Temps, temps) {
			t.Errorf("a chip with fans only has a temperature: %+v", *got.Temps)
		}
	}
	none := NewCollector(fstest.MapFS{}, clock.NewFake(time.Unix(100, 0)), nil, nil).Read(t.Context(), 100, true, Filters{})
	if none.Fans == nil || len(*none.Fans) != 0 {
		t.Errorf("no hwmon = %+v", none.Fans)
	}
}
