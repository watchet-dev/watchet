package metrics

import (
	"context"
	"errors"
	"fmt"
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

// mountPoint is one file system of the mount list. A user can mount FUSE ones without any rights.
type mountPoint struct {
	path string
	fuse bool
}

// readMounts lists the mounts to read; partial means that a line could not be read or that there are more than 64.
func readMounts(root fs.FS, exclude []string) (mounts []string, partial bool, err error) {
	raw, err := fs.ReadFile(root, "proc/self/mountinfo")
	if err != nil {
		return nil, false, err
	}
	byDevice := make(map[string]mountPoint)
	for line := range strings.SplitSeq(string(raw), "\n") {
		if line == "" {
			continue
		}
		before, after, ok := strings.Cut(line, " - ")
		header, filesystem := strings.Fields(before), strings.Fields(after)
		// An empty mount source leaves only two fields after the separator.
		if !ok || len(header) < 6 || len(filesystem) == 0 {
			partial = true
			continue
		}
		if pseudoFS(filesystem[0]) {
			continue
		}
		mount, err := decodeMount(header[4])
		if err != nil || !strings.HasPrefix(mount, "/") {
			partial = true
			continue
		}
		if len(mount) > 128 || matches(exclude, mount, true) {
			continue
		}
		device := header[2]
		if previous, ok := byDevice[device]; !ok || len(mount) < len(previous.path) {
			byDevice[device] = mountPoint{mount, filesystem[0] == "fuse" || strings.HasPrefix(filesystem[0], "fuse.")}
		}
	}
	// FUSE mounts come last, so that those of a user never push the server's own disks over the cap.
	points := slices.SortedFunc(maps.Values(byDevice), func(a, b mountPoint) int {
		switch {
		case a.fuse == b.fuse:
			return strings.Compare(a.path, b.path)
		case a.fuse:
			return 1
		default:
			return -1
		}
	})
	seen := make(map[string]bool, len(points))
	for _, point := range points {
		if seen[point.path] {
			continue
		}
		seen[point.path] = true
		if len(mounts) == maxMounts {
			return mounts, true, nil
		}
		mounts = append(mounts, point.path)
	}
	return mounts, partial, nil
}

func pseudoFS(name string) bool {
	switch name {
	case "proc", "sysfs", "tmpfs", "devtmpfs", "devpts", "overlay", "squashfs", "cgroup", "cgroup2", "autofs",
		"mqueue", "debugfs", "tracefs", "securityfs", "pstore", "bpf", "configfs", "fusectl", "hugetlbfs",
		"binfmt_misc", "nsfs", "ramfs", "rpc_pipefs", "efivarfs", "fuse.lxcfs", "fuse.snapfuse", "nfsd",
		"selinuxfs", "devfs", "iso9660", "udf", "erofs":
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
	maxMounts     = 64
	// maxMountBytes is the largest mount the hub stores (S3-ING-1). Network and FUSE mounts can report more.
	maxMountBytes = 1 << 50
)

var (
	errMountList     = errors.New("more than 64 mounts, or a line that cannot be read")
	errMountTooLarge = errors.New("mount larger than 1 PiB")
	// errNoSize is a mount without any blocks: the kernel answers so for a FUSE mount of another user.
	errNoSize = errors.New("mount without a size")
)

type diskResult struct {
	mount string
	row   Disk
	err   error
	at    time.Time
}

func (c *Collector) readDisks(ctx context.Context, sample *Sample, exclude []string) {
	mounts, partial, err := readMounts(c.root, exclude)
	if err != nil {
		c.warn("mounts", err)
		return
	}
	if partial {
		c.warn("mount_list", errMountList)
	}
	maps.DeleteFunc(c.tooLarge, func(mount string, _ struct{}) bool { return !slices.Contains(mounts, mount) })

	entries := make([]Disk, 0, len(mounts))
	defer func() {
		slices.SortStableFunc(entries, func(a, b Disk) int { return strings.Compare(a.Mount, b.Mount) })
		// Names that differ only in bytes outside UTF-8 become equal, and the hub takes a name once.
		entries = slices.CompactFunc(entries, func(a, b Disk) bool { return a.Mount == b.Mount })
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
			c.warnTooLarge(result.mount)
		case errors.Is(result.err, errNoSize):
		case errors.Is(result.err, fs.ErrPermission):
			// A mount in a folder of another user stays out of reach: the rest of the list is complete.
			c.warn("statfs", fmt.Errorf("%s: %w", result.mount, result.err))
		case result.err != nil:
			partial = true
			c.warn("statfs", fmt.Errorf("%s: %w", result.mount, result.err))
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
	// Only the calls of this tick count against the workers: mounts that hang for longer must not take them from the
	// others (S3-COL-8).
	outstanding := 0
	for len(mounts) != 0 || outstanding != 0 {
		if tick.Err() != nil {
			partial = true
			c.warn("statfs", tick.Err())
			return
		}
		if len(mounts) != 0 && outstanding < statfsWorkers {
			if c.tryMount(mounts[0], results) {
				outstanding++
			} else {
				partial = true
			}
			mounts = mounts[1:]
			continue
		}
		select {
		case <-tick.Done():
			partial = true
			c.warn("statfs", tick.Err())
			return
		case result := <-results:
			outstanding--
			record(result)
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

// tryMount reads a mount on its own goroutine, unless the previous read of it is still running.
func (c *Collector) tryMount(mount string, results chan<- diskResult) bool {
	c.mountMu.Lock()
	defer c.mountMu.Unlock()
	if _, running := c.mountCalls[mount]; running {
		return false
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
		results <- diskResult{mount: mount, row: row, err: err, at: at}
	}()
	return true
}

func (s DiskStats) disk(mount string) (Disk, error) {
	if s.Blocks == 0 {
		return Disk{}, errNoSize
	}
	if s.Fragment == 0 || s.Free > s.Blocks || s.Available > s.Blocks {
		return Disk{}, errMalformed
	}
	if s.Blocks > maxMountBytes/s.Fragment {
		return Disk{}, errMountTooLarge
	}
	row := Disk{
		// JSON would write three bytes for each one outside UTF-8 and could take the name over its limit.
		Mount: strings.ToValidUTF8(mount, "?"),
		Total: s.Blocks * s.Fragment, Used: (s.Blocks - s.Free) * s.Fragment,
		// More available than free would put used and available together over the total.
		Avail: min(s.Available, s.Free) * s.Fragment,
	}
	// CephFS and other network file systems answer -1 free files when they do not count them.
	if s.Files != 0 && s.FreeFiles <= s.Files {
		percent := 100 * float64(s.Files-s.FreeFiles) / float64(s.Files)
		row.InodesPct = &percent
	}
	return row, nil
}
