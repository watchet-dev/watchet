package metrics

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

type StatFS interface {
	StatFS(mount string) (DiskStats, error)
}

type DiskStats struct {
	Blocks, Free, Available uint64
	Fragment                uint64
	Files, FreeFiles        uint64
}

func readMounts(root fs.FS, exclude []string) ([]string, bool, error) {
	raw, err := fs.ReadFile(root, "proc/self/mountinfo")
	if err != nil {
		return nil, false, err
	}
	byDevice := make(map[string]string)
	for line := range strings.SplitSeq(string(raw), "\n") {
		if line == "" {
			continue
		}
		before, after, ok := strings.Cut(line, " - ")
		header, filesystem := strings.Fields(before), strings.Fields(after)
		if !ok || len(header) < 6 || len(filesystem) < 3 {
			return nil, false, errMalformed
		}
		if pseudoFS(filesystem[0]) {
			continue
		}
		mount, err := decodeMount(header[4])
		if err != nil || !strings.HasPrefix(mount, "/") {
			return nil, false, errMalformed
		}
		if len(mount) > 128 || matches(exclude, mount, true) {
			continue
		}
		device := header[2]
		if previous, ok := byDevice[device]; !ok || len(mount) < len(previous) {
			byDevice[device] = mount
		}
	}
	mounts := make([]string, 0, len(byDevice))
	for _, mount := range byDevice {
		mounts = append(mounts, mount)
	}
	slices.Sort(mounts)
	mounts = slices.Compact(mounts)
	return mounts[:min(64, len(mounts))], len(mounts) > 64, nil
}

func pseudoFS(name string) bool {
	switch name {
	case "proc", "sysfs", "tmpfs", "devtmpfs", "devpts", "overlay", "squashfs", "cgroup", "cgroup2", "autofs",
		"mqueue", "debugfs", "tracefs", "securityfs", "pstore", "bpf", "configfs", "fusectl", "hugetlbfs",
		"binfmt_misc", "nsfs", "ramfs", "rpc_pipefs", "efivarfs", "fuse.lxcfs", "fuse.snapfuse", "nfsd",
		"selinuxfs", "devfs":
		return true
	default:
		return false
	}
}

func decodeMount(encoded string) (string, error) {
	if !strings.Contains(encoded, "\\") {
		return encoded, nil
	}
	var decoded strings.Builder
	decoded.Grow(len(encoded))
	for i := 0; i < len(encoded); i++ {
		if encoded[i] != '\\' {
			decoded.WriteByte(encoded[i])
			continue
		}
		if i+4 > len(encoded) {
			return "", errMalformed
		}
		value, err := strconv.ParseUint(encoded[i+1:i+4], 8, 8)
		if err != nil || value == 0 {
			return "", errMalformed
		}
		decoded.WriteByte(byte(value))
		i += 3
	}
	return decoded.String(), nil
}

const (
	statfsWorkers = 4
	// maxMountBytes is the largest mount the hub stores (S3-ING-1). Network and FUSE mounts can report more.
	maxMountBytes = 1 << 50
)

var (
	errMountCap      = errors.New("more than 64 mounts")
	errMountTooLarge = errors.New("mount larger than 1 PiB")
)

type diskResult struct {
	row Disk
	err error
	at  time.Time
}

func (c *Collector) readDisks(ctx context.Context, sample *Sample, exclude []string) {
	mounts, partial, err := readMounts(c.root, exclude)
	if err != nil {
		c.warn("mounts", err)
		return
	}
	if partial {
		c.warn("mount_cap", errMountCap)
	}
	maps.DeleteFunc(c.tooLarge, func(mount string, _ struct{}) bool { return !slices.Contains(mounts, mount) })

	entries := make([]Disk, 0, len(mounts))
	defer func() {
		slices.SortFunc(entries, func(a, b Disk) int { return strings.Compare(a.Mount, b.Mount) })
		sample.Disks, sample.DisksPartial = &entries, &partial
	}()

	const budget = 3 * time.Second
	deadline := c.clock.Now().Add(budget)
	tick, cancel := clock.WithTimeout(ctx, c.clock, budget)
	defer cancel()
	results := make(chan diskResult, len(mounts))
	record := func(result diskResult) {
		switch {
		case result.at.After(deadline):
			partial = true
		case errors.Is(result.err, errMountTooLarge):
			c.warnTooLarge(result.row.Mount)
		case result.err != nil:
			partial = true
			c.warn("statfs", result.err)
		default:
			entries = append(entries, result.row)
		}
	}
	defer func() {
		for {
			select {
			case result := <-results:
				record(result)
			default:
				return
			}
		}
	}()
	outstanding := 0
	for len(mounts) != 0 || outstanding != 0 {
		if tick.Err() != nil {
			partial = true
			c.warn("statfs", tick.Err())
			return
		}
		if len(mounts) != 0 {
			launched, previous := c.tryMount(mounts[0], results)
			switch {
			case launched:
				outstanding++
				mounts = mounts[1:]
				continue
			case previous:
				partial = true
				mounts = mounts[1:]
				continue
			}
		}
		select {
		case <-tick.Done():
			partial = true
			c.warn("statfs", tick.Err())
			return
		case result := <-results:
			outstanding--
			record(result)
		case <-c.mountWake:
		}
	}
}

// warnTooLarge logs a mount left out for its size once, until it is unmounted.
func (c *Collector) warnTooLarge(mount string) {
	if _, warned := c.tooLarge[mount]; warned {
		return
	}
	c.tooLarge[mount] = struct{}{}
	c.log.Warn("mount left out of the disk metrics", "mount", mount, "error", errMountTooLarge)
}

func (c *Collector) tryMount(mount string, results chan<- diskResult) (launched, previous bool) {
	c.mountMu.Lock()
	defer c.mountMu.Unlock()
	if _, exists := c.mountCalls[mount]; exists {
		return false, true
	}
	if len(c.mountCalls) >= statfsWorkers {
		return false, false
	}
	c.mountCalls[mount] = struct{}{}
	go func() {
		stats, err := c.statFS.StatFS(mount)
		at := c.clock.Now()
		var row Disk
		if err == nil {
			row, err = stats.disk(mount)
		}
		c.mountMu.Lock()
		delete(c.mountCalls, mount)
		c.mountMu.Unlock()
		results <- diskResult{row: row, err: err, at: at}
		select {
		case c.mountWake <- struct{}{}:
		default:
		}
	}()
	return true, false
}

func (s DiskStats) disk(mount string) (Disk, error) {
	if s.Fragment == 0 || s.Free > s.Blocks || s.Available > s.Blocks || s.FreeFiles > s.Files {
		return Disk{}, errMalformed
	}
	if s.Blocks > maxMountBytes/s.Fragment {
		return Disk{Mount: mount}, errMountTooLarge
	}
	row := Disk{
		Mount: mount, Total: s.Blocks * s.Fragment, Used: (s.Blocks - s.Free) * s.Fragment,
		Avail: s.Available * s.Fragment,
	}
	if s.Files != 0 {
		percent := 100 * float64(s.Files-s.FreeFiles) / float64(s.Files)
		row.InodesPct = &percent
	}
	return row, nil
}
