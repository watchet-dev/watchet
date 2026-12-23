package metrics

import (
	"io/fs"
	"path"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// hwmonTree lays chips out like sysfs: the class directory holds links, the files are in the device's directory.
func hwmonTree(chips map[string]map[string]string) fstest.MapFS {
	tree := fstest.MapFS{"sys/class/hwmon": {Mode: fs.ModeDir | 0o755}}
	for device, files := range chips {
		link := "sys/class/hwmon/" + path.Base(device)
		tree[link] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("../../devices/" + device)}
		for name, content := range files {
			tree[path.Join("sys/devices", device, name)] = &fstest.MapFile{Data: []byte(content + "\n")}
		}
	}
	return tree
}

func celsius(v float64) *float64 { return &v }

func readTemps(t *testing.T, root fs.FS, disks bool) *[]Temp {
	t.Helper()
	c := NewCollector(root, clock.NewFake(time.Unix(100, 0)), nil, nil)
	return c.Read(t.Context(), 100, disks, Filters{}).Temps
}

func TestS3_COL_10_S3_MSG_5_SensorsByDevice(t *testing.T) {
	pci := "pci0000:00/0000:00:06.0/0000:01:00.0/"
	tree := hwmonTree(map[string]map[string]string{
		"platform/coretemp.0/hwmon/hwmon7": {"name": "coretemp", "temp1_input": "61000", "temp1_label": "Package id 0", "temp2_input": "62500"},
		"platform/coretemp.1/hwmon/hwmon1": {"name": "coretemp", "temp1_input": "58000"},
		"pci0000:00/0000:00:18.3/hwmon/hwmon2": {
			"name": "k10temp", "temp1_input": "90000", "temp1_label": "Tctl", "temp2_input": "63000", "temp2_label": "Tdie",
		},
		pci + "nvme/nvme0/hwmon3":                                {"name": "nvme", "temp1_input": "41850", "temp1_label": "Composite", "temp2_input": "70850"},
		"pci0000:00/old/hwmon/hwmon4":                            {"name": "nvme", "temp1_input": "39000", "device/nvme/nvme1/model": "x"},
		"pci0000:00/ata1/host0/target0:0:0/0:0:0:0/hwmon/hwmon5": {"name": "drivetemp", "temp1_input": "34000", "device/block/sda/size": "1"},
		"virtual/thermal/thermal_zone0/hwmon0":                   {"name": "acpitz", "temp1_input": "27800"},
		"virtual/thermal/thermal_zone1/hwmon6":                   {"name": "acpitz", "temp1_input": "29800"},
		"platform/nct/hwmon/hwmon8":                              {"name": "nct6775", "temp1_input": "127000", "temp2_input": "-61000"},
		pci + "hwmon/hwmon9":                                     {"name": "amdgpu", "temp1_input": "77000"},
		"platform/cooling_fan/hwmon/hwmon10":                     {"name": "pwmfan", "fan1_input": "3276"},
	})
	cpu, board := Temp{"CPU", "cpu", celsius(63)}, []Temp{{"acpitz", "other", celsius(29.8)}, {"nct6775", "other", nil}}
	disks := []Temp{{"nvme0", "disk", celsius(41.85)}, {"nvme1", "disk", celsius(39)}, {"sda", "disk", celsius(34)}}
	if got, want := readTemps(t, tree, true), append(append([]Temp{cpu}, disks...), board...); !reflect.DeepEqual(*got, want) {
		t.Errorf("disk tick = %+v", *got)
	}
	if got, want := readTemps(t, tree, false), append([]Temp{cpu}, board...); !reflect.DeepEqual(*got, want) {
		t.Errorf("between disk ticks = %+v", *got)
	}
}

func TestS3_COL_10_RaspberryPi(t *testing.T) {
	tree := hwmonTree(map[string]map[string]string{
		"virtual/thermal/thermal_zone0/hwmon0": {"name": "cpu_thermal", "temp1_input": "56750"},
		"platform/axi/adc/hwmon/hwmon1":        {"name": "rp1_adc", "temp1_input": "54310", "in1_input": "1470"},
		"platform/firmware/hwmon/hwmon3":       {"name": "rpi_volt", "in0_lcrit_alarm": "0"},
	})
	want := []Temp{{"CPU", "cpu", celsius(56.75)}, {"rp1_adc", "other", celsius(54.31)}}
	if got := readTemps(t, tree, true); !reflect.DeepEqual(*got, want) {
		t.Fatalf("temps = %+v", *got)
	}
}

func TestS3_COL_10_NoSensorsAndUnreadable(t *testing.T) {
	if got := readTemps(t, fstest.MapFS{}, true); got == nil || len(*got) != 0 {
		t.Fatalf("no hwmon = %+v", got)
	}
	if got := readTemps(t, fstest.MapFS{"sys/class/hwmon": {Data: []byte("x")}}, true); got != nil {
		t.Fatalf("unlistable hwmon = %+v", *got)
	}
	long := strings.Repeat("é", 40)
	tree := hwmonTree(map[string]map[string]string{
		"a/hwmon0": {"name": "cpu_thermal", "temp1_input": "nonsense"},
		"b/hwmon1": {"name": long, "temp1_input": "30000"},
	})
	want := []Temp{{"CPU", "cpu", nil}, {strings.Repeat("é", 32), "other", celsius(30)}}
	if got := readTemps(t, tree, true); !reflect.DeepEqual(*got, want) {
		t.Fatalf("temps = %+v", *got)
	}
}

// The hub refuses a whole message over one sensor name that repeats or does not print.
func TestS3_COL_10_S3_MSG_5_NamesTheHubAccepts(t *testing.T) {
	tree := hwmonTree(map[string]map[string]string{
		"a/hwmon0":          {"name": "coretemp", "temp1_input": "61000"},
		"b/hwmon1":          {"name": "CPU", "temp1_input": "30000"},
		"nvme/nvme0/hwmon2": {"name": "nvme", "temp1_input": "40000"},
		"c/hwmon3":          {"name": "nvme0", "temp1_input": "31000"},
		"d/hwmon4":          {"name": "bo\x01ard", "temp1_input": "32000"},
		"e/hwmon5":          {"name": "\x01\x02", "temp1_input": "33000"},
	})
	want := []Temp{{"CPU", "cpu", celsius(61)}, {"nvme0", "disk", celsius(40)}, {"board", "other", celsius(32)}}
	if got := readTemps(t, tree, true); !reflect.DeepEqual(*got, want) {
		t.Fatalf("temps = %+v", *got)
	}
}

// hungFS blocks every read of one file until it is released.
type hungFS struct {
	fstest.MapFS
	file    string
	release chan struct{}
	blocked atomic.Int32
}

func (f *hungFS) Open(name string) (fs.File, error) {
	if name == f.file {
		f.blocked.Add(1)
		<-f.release
	}
	return f.MapFS.Open(name)
}

func (f *hungFS) ReadFile(name string) ([]byte, error) {
	if name == f.file {
		f.blocked.Add(1)
		<-f.release
	}
	return f.MapFS.ReadFile(name)
}

func TestS3_COL_11_HungChip(t *testing.T) {
	tree := &hungFS{MapFS: hwmonTree(map[string]map[string]string{
		"a/hwmon0":            {"name": "cpu_thermal", "temp1_input": "50000"},
		"nvme/nvme0/hwmon1":   {"name": "nvme", "temp1_input": "40000"},
		"scsi/device/hwmon22": {"name": "drivetemp", "temp1_input": "30000", "device/block/sda/size": "1"},
	}), file: "sys/class/hwmon/hwmon1/temp1_input", release: make(chan struct{})}
	tree.MapFS["proc/uptime"] = &fstest.MapFile{Data: []byte("42.5 1\n")}
	c := clock.NewFake(time.Unix(100, 0))
	reader := NewCollector(tree, c, nil, nil)
	want := []Temp{{"CPU", "cpu", celsius(50)}, {"nvme0", "disk", nil}, {"sda", "disk", celsius(30)}}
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
			// The first tick can end before the other chips answered on a loaded machine.
			if got.Temps == nil || (*got.Temps)[1] != want[1] || tick > 0 && !reflect.DeepEqual(*got.Temps, want) || got.Uptime == nil {
				t.Fatalf("tick %d: %+v", tick, got.Temps)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("tick %d blocked by a hung chip", tick)
		}
	}
	if n := tree.blocked.Load(); n != 1 {
		t.Fatalf("%d reads of the hung chip", n)
	}
	close(tree.release)
	for range 1000 {
		got := reader.Read(t.Context(), 200, true, Filters{})
		if c := (*got.Temps)[1].C; c != nil && *c == 40 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the chip is not read again after it answered")
}
