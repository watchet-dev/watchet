package metrics

import (
	"errors"
	"io/fs"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
)

type cpuCounters [8]uint64

func readCPU(root fs.FS) (cpuCounters, error) {
	var counters cpuCounters
	raw, err := fs.ReadFile(root, "proc/stat")
	if err != nil {
		return counters, err
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "cpu" {
			continue
		}
		if len(fields) < len(counters)+1 {
			break
		}
		for i := range counters {
			counters[i], err = unsigned(fields[i+1])
			if err != nil {
				return counters, err
			}
		}
		return counters, nil
	}
	return counters, errMalformed
}

func cpuPercent(previous *cpuCounters, next cpuCounters) *float64 {
	if previous == nil {
		return nil
	}
	var total, busy float64
	for i, counter := range next {
		if counter < previous[i] {
			return nil
		}
		delta := float64(counter - previous[i])
		total += delta
		if i != 3 && i != 4 {
			busy += delta
		}
	}
	if total == 0 {
		return nil
	}
	percent := min(100, max(0, 100*busy/total))
	return &percent
}

func readLoad(root fs.FS) (*[3]float64, error) {
	raw, err := fs.ReadFile(root, "proc/loadavg")
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 3 {
		return nil, errMalformed
	}
	var load [3]float64
	for i := range load {
		load[i], err = nonnegative(fields[i])
		if err != nil {
			return nil, err
		}
	}
	return &load, nil
}

func readMemInfo(root fs.FS) (map[string]uint64, error) {
	raw, err := fs.ReadFile(root, "proc/meminfo")
	if err != nil {
		return nil, err
	}
	data := make(map[string]uint64, 7)
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "MemTotal:", "MemAvailable:", "MemFree:", "Buffers:", "Cached:", "SwapTotal:", "SwapFree:":
			if len(fields) < 3 || fields[2] != "kB" {
				return nil, errMalformed
			}
			value, err := unsigned(fields[1])
			if err != nil || value > math.MaxUint64/1024 {
				return nil, errMalformed
			}
			data[fields[0]] = value * 1024
		}
	}
	return data, nil
}

func memoryFrom(data map[string]uint64) *Memory {
	total, totalOK := data["MemTotal:"]
	buffers, buffersOK := data["Buffers:"]
	cache, cacheOK := data["Cached:"]
	if !totalOK || !buffersOK || !cacheOK || buffers > math.MaxUint64-cache {
		return nil
	}
	cached := buffers + cache
	available, ok := data["MemAvailable:"]
	if !ok {
		free, ok := data["MemFree:"]
		if !ok || free > math.MaxUint64-cached {
			return nil
		}
		available = free + cached
	}
	if available > total {
		return nil
	}
	return &Memory{Used: total - available, Total: total, Cached: cached}
}

func swapFrom(data map[string]uint64) *Swap {
	total, totalOK := data["SwapTotal:"]
	free, freeOK := data["SwapFree:"]
	if !totalOK || !freeOK || free > total {
		return nil
	}
	return &Swap{Used: total - free, Total: total}
}

func readUptime(root fs.FS) (*uint64, error) {
	raw, err := fs.ReadFile(root, "proc/uptime")
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return nil, errMalformed
	}
	seconds, err := nonnegative(fields[0])
	if err != nil || seconds >= float64(math.MaxUint64) {
		return nil, errMalformed
	}
	whole := uint64(seconds)
	return &whole, nil
}

type pair struct{ first, second uint64 }

type rateSnapshot struct {
	at     time.Time
	values map[string]pair
}

func (snapshot *rateSnapshot) update(next map[string]pair, now time.Time, units float64) (float64, float64, bool) {
	previous := *snapshot
	*snapshot = rateSnapshot{at: now, values: next}
	seconds := now.Sub(previous.at).Seconds()
	if previous.values == nil || seconds <= 0 {
		return 0, 0, false
	}
	var first, second float64
	for name, cur := range next {
		old, ok := previous.values[name]
		if !ok || cur.first < old.first || cur.second < old.second {
			continue
		}
		first += float64(cur.first - old.first)
		second += float64(cur.second - old.second)
	}
	return first * units / seconds, second * units / seconds, true
}

func readNet(root fs.FS, exclude []string) (map[string]pair, error) {
	raw, err := fs.ReadFile(root, "proc/net/dev")
	if err != nil {
		return nil, err
	}
	values, physical := make(map[string]pair), make(map[string]pair)
	for line := range strings.SplitSeq(string(raw), "\n") {
		name, counters, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		name = strings.TrimSpace(name)
		if matches(exclude, name, false) {
			continue
		}
		fields := strings.Fields(counters)
		if len(fields) < 9 {
			return nil, errMalformed
		}
		read, err := unsigned(fields[0])
		if err != nil {
			return nil, err
		}
		write, err := unsigned(fields[8])
		if err != nil {
			return nil, err
		}
		values[name] = pair{read, write}
		if _, err := fs.Stat(root, "sys/class/net/"+name+"/device"); err == nil {
			physical[name] = pair{read, write}
		}
	}
	// The traffic of a bond, VLAN, bridge or tunnel passes a network card too and would count twice. A container or a
	// small virtual server may have no card at all.
	if len(physical) != 0 {
		return physical, nil
	}
	return values, nil
}

func readDiskIO(root fs.FS) (map[string]pair, error) {
	blocks, err := fs.ReadDir(root, "sys/block")
	if err != nil {
		return nil, err
	}
	disks := make(map[string]bool, len(blocks))
	for _, block := range blocks {
		name := block.Name()
		if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") || strings.HasPrefix(name, "zram") ||
			strings.HasPrefix(name, "zd") { // a ZFS volume lies on the disks of its pool
			continue
		}
		slaves, err := fs.ReadDir(root, "sys/block/"+name+"/slaves")
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		disks[name] = len(slaves) == 0
	}
	raw, err := fs.ReadFile(root, "proc/diskstats")
	if err != nil {
		return nil, err
	}
	values := make(map[string]pair)
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || !disks[fields[2]] {
			continue
		}
		if len(fields) < 10 {
			return nil, errMalformed
		}
		read, err := unsigned(fields[5])
		if err != nil {
			return nil, err
		}
		write, err := unsigned(fields[9])
		if err != nil {
			return nil, err
		}
		values[fields[2]] = pair{read, write}
	}
	return values, nil
}

func matches(patterns []string, value string, prefixGlob bool) bool {
	for _, pattern := range patterns {
		match, _ := path.Match(pattern, value)
		if match || prefixGlob && strings.HasSuffix(pattern, "/*") && strings.HasPrefix(value, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}

func unsigned(field string) (uint64, error) {
	value, err := strconv.ParseUint(field, 10, 64)
	if err != nil {
		return 0, errMalformed
	}
	return value, nil
}

func nonnegative(field string) (float64, error) {
	value, err := strconv.ParseFloat(field, 64)
	if err != nil || value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, errMalformed
	}
	return value, nil
}
