package metrics

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

type readingTree struct{ current fs.FS }

func (tree *readingTree) Open(name string) (fs.File, error) { return tree.current.Open(name) }

type statFunc func(string) (DiskStats, error)

func (f statFunc) StatFS(path string) (DiskStats, error) { return f(path) }

func TestS3_COL_1_S3_COL_2_S3_COL_3_S3_COL_4_S3_COL_5_S3_COL_6_S3_COL_7_FixtureReadings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cpu    float64
		load   [3]float64
		mem    Memory
		swap   Swap
		net    Network
		io     DiskIO
		uptime uint64
		mounts []string
	}{
		{
			"pi5", 100 * 37.0 / 404,
			[3]float64{1.44, 2.17, 2.15},
			Memory{2913508 * 1024, 8145732 * 1024, 3127952 * 1024},
			Swap{2072584 * 1024, 8388604 * 1024},
			Network{},
			DiskIO{77824, 387072},
			152915,
			[]string{"/"},
		},
		{
			"amd64", 26.25,
			[3]float64{0.80, 0.72, 0.70},
			Memory{8768000 * 1024, 32768000 * 1024, 8250000 * 1024},
			Swap{250000 * 1024, 2000000 * 1024},
			Network{2048, 1024},
			DiskIO{12800, 30720},
			12347,
			[]string{"/", "/srv/media drive"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := clock.NewFake(time.Unix(100, 0))
			tree := &readingTree{current: os.DirFS("testdata/" + tc.name + "/1")}
			fake := statFunc(func(string) (DiskStats, error) {
				return DiskStats{Blocks: 100, Free: 25, Available: 20, Fragment: 4096, Files: 40, FreeFiles: 30}, nil
			})
			reader := NewCollector(tree, c, nil, fake)
			exclude := Filters{Mounts: []string{"/boot", "/boot/*", "/snap/*"}, NICs: []string{"lo", "veth*", "docker*", "br-*"}}
			first := reader.Read(t.Context(), 100, false, exclude)
			if first.CPU != nil || first.Net != nil || first.DiskIO != nil || first.Disks != nil {
				t.Fatalf("priming sample = %+v", first)
			}
			c.Advance(2 * time.Second)
			tree.current = os.DirFS("testdata/" + tc.name + "/2")
			got := reader.Read(t.Context(), 102, true, exclude)
			if got.TS != 102 || got.CPU == nil || math.Abs(*got.CPU-tc.cpu) > 1e-9 ||
				!reflect.DeepEqual(got.Load, &tc.load) || !reflect.DeepEqual(got.Mem, &tc.mem) ||
				!reflect.DeepEqual(got.Swap, &tc.swap) || !reflect.DeepEqual(got.Net, &tc.net) ||
				!reflect.DeepEqual(got.DiskIO, &tc.io) || !reflect.DeepEqual(got.Uptime, &tc.uptime) {
				t.Fatalf("sample values = %s", sampleValues(got))
			}
			var mounts []string
			for _, disk := range *got.Disks {
				mounts = append(mounts, disk.Mount)
				if disk.Total != 409600 || disk.Used != 307200 || disk.Avail != 81920 || disk.InodesPct == nil || *disk.InodesPct != 25 {
					t.Errorf("disk values = %+v", disk)
				}
			}
			if !reflect.DeepEqual(mounts, tc.mounts) || got.DisksPartial == nil || *got.DisksPartial {
				t.Fatalf("mounts = %v, sample = %s", mounts, sampleValues(got))
			}
		})
	}
}

func sampleValues(s Sample) string {
	return fmt.Sprintf("ts=%d cpu=%v load=%v memory=%v swap=%v net=%v diskio=%v uptime=%v disks=%v partial=%v",
		s.TS, value(s.CPU), value(s.Load), value(s.Mem), value(s.Swap), value(s.Net),
		value(s.DiskIO), value(s.Uptime), value(s.Disks), value(s.DisksPartial))
}

func value[T any](ptr *T) any {
	if ptr == nil {
		return nil
	}
	return *ptr
}

func TestS3_COL_1_S3_COL_3_S3_COL_4_CounterResetAndMissingAvailable(t *testing.T) {
	c := clock.NewFake(time.Unix(100, 0))
	tree := fstest.MapFS{
		"proc/stat":    {Data: []byte("cpu 200 0 20 400 10 0 0 0\n")},
		"proc/meminfo": {Data: []byte("MemTotal: 100 kB\nMemFree: 7 kB\nBuffers: 3 kB\nCached: 10 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n")},
		"proc/net/dev": {Data: []byte("eth0: 100 1 0 0 0 0 0 0 600 1\neth1: 99 1 0 0 0 0 0 0 200 1\n")},
	}
	r := NewCollector(tree, c, nil, nil)
	r.Read(t.Context(), 100, false, Filters{})
	tree["proc/stat"].Data = []byte("cpu 100 0 30 800 20 0 0 0\n")
	tree["proc/net/dev"].Data = []byte("eth0: 4 2 0 0 0 0 0 0 800 2\neth1: 111 2 0 0 0 0 0 0 250 2\neth2: 500 2 0 0 0 0 0 0 500 2\n")
	c.Advance(2 * time.Second)
	got := r.Read(t.Context(), 102, false, Filters{})
	if got.CPU != nil || got.Mem == nil || got.Mem.Used != 80*1024 || got.Net == nil || *got.Net != (Network{6, 25}) {
		t.Fatal(sampleValues(got))
	}
}

func TestS3_COL_4_S3_COL_5_TrafficCountsOnce(t *testing.T) {
	t.Parallel()
	const header = "Inter-|   Receive |  Transmit\n face |bytes |bytes\n"
	line := func(name string, bytes int) string {
		return fmt.Sprintf("%6s: %d 0 0 0 0 0 0 0 %d 0 0 0 0 0 0 0\n", name, bytes, 2*bytes)
	}
	tree := fstest.MapFS{
		"proc/net/dev":              {Data: []byte(header + line("eth0", 100) + line("eth1", 10) + line("bond0", 110) + line("bond0.5", 110) + line("wg0", 7))},
		"sys/class/net/eth0/device": {Mode: fs.ModeDir},
		"sys/class/net/eth1/device": {Mode: fs.ModeDir},
		"proc/diskstats":            {Data: []byte("8 0 sda 1 0 100 0 1 0 200 0\n230 0 zd0 1 0 90 0 1 0 190 0\n")},
		"sys/block/sda/size":        {},
		"sys/block/zd0/size":        {},
	}
	for _, tt := range []struct {
		exclude []string
		want    map[string]pair
	}{
		{nil, map[string]pair{"eth0": {100, 200}, "eth1": {10, 20}}},
		{[]string{"eth1"}, map[string]pair{"eth0": {100, 200}}},
		{[]string{"eth*", "bond*"}, map[string]pair{"wg0": {7, 14}}},
	} {
		if got, err := readNet(tree, tt.exclude); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("without %v: %v, %v", tt.exclude, got, err)
		}
	}
	if got, err := readDiskIO(tree); err != nil || !reflect.DeepEqual(got, map[string]pair{"sda": {100, 200}}) {
		t.Errorf("disk I/O: %v, %v", got, err)
	}
}

func TestS3_COL_7_MountFilterAndCap(t *testing.T) {
	var input strings.Builder
	fmt.Fprintf(&input, "9 1 1:1 / /%s rw - ext4 /dev/sda rw\n", strings.Repeat("a", 128))
	for i := range 70 {
		fmt.Fprintf(&input, "%d 1 8:%d / /mnt/%02d rw - ext4 /dev/sda rw\n", i+10, i, i)
	}
	input.WriteString("99 1 9:0 / /mnt/00 rw - ext4 /dev/sdb rw\n")
	mounts := func(info string) ([]string, bool) {
		t.Helper()
		got, partial, err := readMounts(fstest.MapFS{"proc/self/mountinfo": {Data: []byte(info)}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return got, partial
	}
	got, partial := mounts(input.String())
	if len(got) != 64 || got[0] != "/mnt/00" || got[1] != "/mnt/01" || got[63] != "/mnt/63" || !partial {
		t.Fatalf("mounts = %v, %v", got, partial)
	}

	// FUSE mounts are the last ones, whatever their names are.
	input.Reset()
	for i := range 64 {
		fmt.Fprintf(&input, "%d 1 0:%d / /home/user/%02d rw - fuse.sshfs host: rw\n", i+10, i, i)
	}
	input.WriteString("99 1 8:1 / /var rw - ext4 /dev/sda1 rw\n")
	if got, partial = mounts(input.String()); len(got) != 64 || got[0] != "/var" || got[1] != "/home/user/00" || !partial {
		t.Fatalf("mounts behind FUSE ones = %v, %v", got, partial)
	}

	// An empty source leaves two fields; read-only images are always full and never listed.
	got, partial = mounts("1 1 8:1 / / rw - ext4 /dev/sda1 rw\n2 1 0:5 / /x rw - tmpfs  rw\n3 1 0:6 / /data rw - zfs  rw\n" +
		"4 1 7:0 / /iso ro - iso9660 /dev/loop0 ro\n")
	if !slices.Equal(got, []string{"/", "/data"}) || partial {
		t.Fatalf("mounts with an empty source = %v, %v", got, partial)
	}
	if got, partial = mounts("1 1 8:1 / / rw - ext4 /dev/sda1 rw\nnot a mount\n"); !slices.Equal(got, []string{"/"}) || !partial {
		t.Fatalf("mounts beside an unreadable line = %v, %v", got, partial)
	}
}

func TestS3_COL_8_StatfsTimeoutAndFailure(t *testing.T) {
	c := clock.NewFake(time.Unix(100, 0))
	var input strings.Builder
	for i := range 10 {
		fmt.Fprintf(&input, "%d 1 8:%d / /hang/%02d rw - ext4 /dev/sda rw\n", i+10, i, i)
	}
	tree := fstest.MapFS{
		"proc/self/mountinfo": {Data: []byte(input.String())},
		"proc/uptime":         {Data: []byte("1000.25 0.25")},
	}
	block := make(chan struct{})
	defer close(block)
	started := make(chan string, 12)
	r := NewCollector(tree, c, nil, statFunc(func(p string) (DiskStats, error) {
		started <- p
		<-block
		return DiskStats{}, errors.New("hung mount")
	}))
	for i := range 3 {
		result := make(chan Sample, 1)
		go func() { result <- r.Read(t.Context(), 100+int64(i), true, Filters{}) }()
		for range []int{4, 4, 2}[i] {
			select {
			case <-started:
			case <-time.After(30 * time.Second):
				t.Fatal("worker did not start")
			}
		}
		deadline := time.After(30 * time.Second)
		for {
			if c.WaitersIn(3*time.Second) != 0 {
				c.Advance(3 * time.Second)
			}
			select {
			case s := <-result:
				if s.DisksPartial == nil || !*s.DisksPartial || s.Disks == nil || len(*s.Disks) != 0 || s.Uptime == nil || *s.Uptime != 1000 {
					t.Fatalf("hung sample = %s", sampleValues(s))
				}
			case <-deadline:
				t.Fatal("hung statfs stopped the sampler")
			default:
				time.Sleep(time.Millisecond)
				continue
			}
			break
		}
	}
	if len(started) != 0 {
		t.Fatalf("%d second calls to a mount that hangs", len(started))
	}

	tree = fstest.MapFS{"proc/self/mountinfo": {Data: []byte("2 1 8:1 / /bad rw - ext4 /dev/sda rw\n3 1 8:2 / /good rw - ext4 /dev/sdb rw\n")}}
	r = NewCollector(tree, c, nil, statFunc(func(p string) (DiskStats, error) {
		if p == "/bad" {
			return DiskStats{}, errors.New("unreadable")
		}
		return DiskStats{Blocks: 10, Free: 5, Available: 4, Fragment: 1024}, nil
	}))
	got := r.Read(t.Context(), 110, true, Filters{})
	if got.Disks == nil || len(*got.Disks) != 1 || (*got.Disks)[0].Mount != "/good" ||
		(*got.Disks)[0].InodesPct != nil || got.DisksPartial == nil || !*got.DisksPartial {
		t.Fatal(sampleValues(got))
	}
}

func TestS3_COL_8_HungMountsLeaveTheOthers(t *testing.T) {
	c := clock.NewFake(time.Unix(100, 0))
	tree := fstest.MapFS{"proc/self/mountinfo": {Data: []byte(`1 1 8:1 / / rw - ext4 /dev/sda1 rw
2 1 0:41 / /mnt/nas-1 rw - nfs4 nas:/1 rw
3 1 0:42 / /mnt/nas-2 rw - nfs4 nas:/2 rw
4 1 0:43 / /mnt/nas-3 rw - nfs4 nas:/3 rw
5 1 0:44 / /mnt/nas-4 rw - nfs4 nas:/4 rw
6 1 8:2 / /var rw - ext4 /dev/sda2 rw
`)}}
	block := make(chan struct{})
	defer close(block)
	var hanging atomic.Int32
	r := NewCollector(tree, c, nil, statFunc(func(p string) (DiskStats, error) {
		if strings.HasPrefix(p, "/mnt/") {
			hanging.Add(1)
			<-block
		}
		return DiskStats{Blocks: 10, Free: 5, Available: 4, Fragment: 1024}, nil
	}))
	for i := range 3 {
		result := make(chan Sample, 1)
		go func() { result <- r.Read(t.Context(), 100+int64(i), true, Filters{}) }()
		var got Sample
		deadline := time.After(30 * time.Second)
		for done := false; !done; {
			select {
			case got = <-result:
				done = true
			case <-deadline:
				t.Fatal("hung mounts stopped the sampler")
			case <-time.After(time.Millisecond):
				// The first tick waits for the hung calls; later ones have no call to wait for. Time goes on only once all
				// four hang: a call left for the next tick would hang there.
				if i == 0 && hanging.Load() == 4 && c.WaitersIn(3*time.Second) != 0 {
					c.Advance(3 * time.Second)
				}
			}
		}
		if got.Disks == nil || got.DisksPartial == nil || !*got.DisksPartial {
			t.Fatalf("tick %d = %s", i, sampleValues(got))
		}
		if i > 0 && (len(*got.Disks) != 2 || (*got.Disks)[0].Mount != "/" || (*got.Disks)[1].Mount != "/var") {
			t.Fatalf("tick %d misses a disk that answers: %s", i, sampleValues(got))
		}
	}
}

func TestS3_COL_8_OddStatistics(t *testing.T) {
	t.Parallel()
	names := []string{"/ceph", "/other-user", "/no-permission", "/reserved", "/\xff" + strings.Repeat("a", 126), "/twin-\xfe", "/twin-\xff"}
	var info strings.Builder
	for i, name := range names {
		fmt.Fprintf(&info, "%d 1 0:%d / %s rw - ceph server:/ rw\n", i+2, i+1, name)
	}
	r := NewCollector(fstest.MapFS{"proc/self/mountinfo": {Data: []byte(info.String())}}, clock.NewFake(time.Unix(100, 0)), nil,
		statFunc(func(p string) (DiskStats, error) {
			switch p {
			case "/ceph":
				return DiskStats{Blocks: 10, Free: 5, Available: 5, Fragment: 1024, Files: 7, FreeFiles: math.MaxUint64}, nil
			case "/other-user":
				return DiskStats{}, nil
			case "/no-permission":
				return DiskStats{}, syscall.EACCES
			}
			return DiskStats{Blocks: 10, Free: 5, Available: 9, Fragment: 1024}, nil
		}))
	got := r.Read(t.Context(), 100, true, Filters{})
	if got.Disks == nil || len(*got.Disks) != 4 || got.DisksPartial == nil || *got.DisksPartial {
		t.Fatal(sampleValues(got))
	}
	for i, want := range []string{"/?" + strings.Repeat("a", 126), "/ceph", "/reserved", "/twin-?"} {
		disk := (*got.Disks)[i]
		if disk.Mount != want || disk.Total != 10240 || disk.Used != 5120 || disk.Avail != 5120 || disk.InodesPct != nil {
			t.Errorf("disk %d = %+v, want mount %q", i, disk, want)
		}
	}
}

func TestS3_COL_8_TooLargeMountIsLeftOut(t *testing.T) {
	t.Parallel()
	mounts := func(list ...string) *fstest.MapFile {
		var info strings.Builder
		for i, mount := range list {
			fmt.Fprintf(&info, "%d 1 0:%d / %s rw - nfs4 server:/ rw\n", i+2, i+1, mount)
		}
		return &fstest.MapFile{Data: []byte(info.String())}
	}
	tree := fstest.MapFS{"proc/self/mountinfo": mounts("/", "/limit", "/efs", "/whole")}
	c := clock.NewFake(time.Unix(100, 0))
	var log bytes.Buffer
	r := NewCollector(tree, c, slog.New(slog.NewTextHandler(&log, nil)), statFunc(func(p string) (DiskStats, error) {
		switch p {
		case "/limit":
			return DiskStats{Blocks: 1 << 38, Free: 1 << 38, Available: 1 << 38, Fragment: 4096}, nil
		case "/efs":
			return DiskStats{Blocks: 8796093022207, Free: 8796093022000, Available: 8796093022000, Fragment: 1 << 20}, nil
		case "/whole":
			return DiskStats{Blocks: math.MaxUint64, Free: math.MaxUint64, Available: math.MaxUint64, Fragment: 4096}, nil
		}
		return DiskStats{Blocks: 100, Free: 5, Available: 5, Fragment: 4096}, nil
	}))
	read := func() {
		t.Helper()
		c.Advance(2 * time.Hour)
		got := r.Read(t.Context(), c.Now().Unix(), true, Filters{})
		if got.Disks == nil || len(*got.Disks) != 2 || (*got.Disks)[0].Mount != "/" || (*got.Disks)[1].Mount != "/limit" ||
			(*got.Disks)[1].Total != 1<<50 || got.DisksPartial == nil || *got.DisksPartial {
			t.Fatal(sampleValues(got))
		}
	}
	warnings := func(mount string) int { return strings.Count(log.String(), "mount="+mount+" ") }
	read()
	read()
	if warnings("/efs") != 1 || warnings("/whole") != 1 || warnings("/limit") != 0 {
		t.Fatalf("one warning per mount expected:\n%s", log.String())
	}
	tree["proc/self/mountinfo"] = mounts("/", "/limit")
	read()
	tree["proc/self/mountinfo"] = mounts("/", "/limit", "/efs")
	read()
	if warnings("/efs") != 2 || warnings("/whole") != 1 {
		t.Fatalf("a mount that came back is warned about again:\n%s", log.String())
	}
}

func TestS3_COL_9_CollectorFailuresAreThrottled(t *testing.T) {
	tree := fstest.MapFS{"proc/uptime": {Data: []byte("123.45 234.00")}}
	c := clock.NewFake(time.Unix(100, 0))
	var log bytes.Buffer
	r := NewCollector(tree, c, slog.New(slog.NewTextHandler(&log, nil)), nil)
	last := r.Read(t.Context(), 100, false, Filters{})
	c.Advance(59 * time.Minute)
	r.Read(t.Context(), 3640, false, Filters{})
	if got := strings.Count(log.String(), "collector=cpu"); got != 1 {
		t.Fatalf("CPU logged %d times in an hour", got)
	}
	c.Advance(time.Minute)
	r.Read(t.Context(), 3700, false, Filters{})
	if got := strings.Count(log.String(), "collector=cpu"); got != 2 || last.CPU != nil || last.Uptime == nil || *last.Uptime != 123 {
		t.Fatalf("failed sample = %s, CPU log count %d", sampleValues(last), got)
	}
}
