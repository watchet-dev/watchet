// Package metrics collects Linux host measurements for the watchet agent.
package metrics

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

type Sample struct {
	TS           int64       `json:"ts"`
	CPU          *float64    `json:"cpu"`
	Load         *[3]float64 `json:"load"`
	Mem          *Memory     `json:"mem"`
	Swap         *Swap       `json:"swap"`
	Net          *Network    `json:"net"`
	DiskIO       *DiskIO     `json:"diskio"`
	Uptime       *uint64     `json:"uptime_s"`
	Disks        *[]Disk     `json:"disks,omitempty"`
	DisksPartial *bool       `json:"disks_partial,omitempty"`
	Temps        *[]Temp     `json:"temps,omitempty"`
}

type Memory struct {
	Used   uint64 `json:"used"`
	Total  uint64 `json:"total"`
	Cached uint64 `json:"cached"`
}

type Swap struct {
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

type Network struct {
	RX float64 `json:"rx"`
	TX float64 `json:"tx"`
}

type DiskIO struct {
	Read  float64 `json:"read"`
	Write float64 `json:"write"`
}

type Disk struct {
	Mount     string   `json:"mount"`
	Used      uint64   `json:"used"`
	Total     uint64   `json:"total"`
	Avail     uint64   `json:"avail"`
	InodesPct *float64 `json:"inodes_pct"`
}

// Filters are the configured mount and NIC exclusion patterns.
type Filters struct {
	Mounts []string
	NICs   []string
}

type Collector struct {
	root   fs.FS
	clock  clock.Clock
	log    *slog.Logger
	statFS StatFS

	cpu      *cpuCounters
	net      rateSnapshot
	diskIO   rateSnapshot
	lastWarn map[string]time.Time
	tooLarge map[string]struct{} // mounts already warned about, see warnTooLarge

	mountMu    sync.Mutex
	mountCalls map[string]struct{}
	mountWake  chan struct{}

	chipMu    sync.Mutex
	chipCalls map[string]struct{}
}

func NewCollector(root fs.FS, c clock.Clock, log *slog.Logger, statFS StatFS) *Collector {
	if statFS == nil {
		statFS = linuxStatFS{}
	}
	if log == nil {
		log = slog.Default()
	}
	return &Collector{
		root: root, clock: c, log: log, statFS: statFS, lastWarn: make(map[string]time.Time),
		tooLarge: make(map[string]struct{}), mountCalls: make(map[string]struct{}), mountWake: make(chan struct{}, 1),
		chipCalls: make(map[string]struct{}),
	}
}

// Read takes one sample. Calls are serialized by the sampler.
func (c *Collector) Read(ctx context.Context, ts int64, disks bool, filters Filters) Sample {
	now := c.clock.Now()
	sample := Sample{TS: ts}
	finishTemps := c.startTemps(ctx, disks)
	cpu, err := readCPU(c.root)
	if err != nil {
		c.warn("cpu", err)
	} else {
		sample.CPU = cpuPercent(c.cpu, cpu)
		c.cpu = &cpu
	}
	sample.Load, err = readLoad(c.root)
	c.warn("load", err)
	meminfo, err := readMemInfo(c.root)
	if err != nil {
		c.warn("memory", err)
		c.warn("swap", err)
	} else {
		sample.Mem = memoryFrom(meminfo)
		sample.Swap = swapFrom(meminfo)
		if sample.Mem == nil {
			c.warn("memory", errMalformed)
		}
		if sample.Swap == nil {
			c.warn("swap", errMalformed)
		}
	}
	net, err := readNet(c.root, filters.NICs)
	if err != nil {
		c.warn("network", err)
	} else if first, second, ok := c.net.update(net, now, 1); ok {
		sample.Net = &Network{RX: first, TX: second}
	}
	io, err := readDiskIO(c.root)
	if err != nil {
		c.warn("diskio", err)
	} else if first, second, ok := c.diskIO.update(io, now, 512); ok {
		sample.DiskIO = &DiskIO{Read: first, Write: second}
	}
	sample.Uptime, err = readUptime(c.root)
	c.warn("uptime", err)
	if disks {
		c.readDisks(ctx, &sample, filters.Mounts)
	}
	finishTemps(&sample)
	return sample
}

var errMalformed = errors.New("invalid collector data")

func (c *Collector) warn(name string, err error) {
	if err == nil {
		return
	}
	now := c.clock.Now()
	if last, ok := c.lastWarn[name]; ok && now.Sub(last) < time.Hour {
		return
	}
	c.lastWarn[name] = now
	c.log.Warn("collector failed", "collector", name, "error", err)
}
