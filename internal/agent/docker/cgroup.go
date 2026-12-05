package docker

import (
	"encoding/hex"
	"io/fs"
	"strconv"
	"strings"
	"time"
)

type usage struct {
	micros uint64
	at     time.Time
}

func (c *Client) cgroup(id string, now time.Time, cores int, next map[string]usage, item *Container) {
	dir := cgroupDir(c.root, id)
	if dir == "" {
		return
	}
	if micros, ok := readCounter(c.root, dir+"/cpu.stat", "usage_usec"); ok {
		next[id] = usage{micros, now}
		if previous, ok := c.previous[id]; ok && micros >= previous.micros && now.After(previous.at) {
			elapsedMicros := now.Sub(previous.at).Seconds() * 1_000_000
			percent := min(100, 100*float64(micros-previous.micros)/(elapsedMicros*float64(cores)))
			item.CPU = &percent
		}
	}
	current, ok := readValue(c.root, dir+"/memory.current", false)
	inactive, haveInactive := readCounter(c.root, dir+"/memory.stat", "inactive_file")
	if ok && haveInactive {
		used := current - min(current, inactive)
		item.MemUsed = &used
	}
	if limit, ok := readValue(c.root, dir+"/memory.max", true); ok {
		item.MemLimit = &limit
	}
}

func cgroupDir(root fs.FS, id string) string {
	if len(id) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(id); err != nil {
		return ""
	}
	for _, dir := range []string{
		"sys/fs/cgroup/system.slice/docker-" + id + ".scope",
		"sys/fs/cgroup/docker/" + id,
	} {
		info, err := fs.Stat(root, dir)
		if err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

func readCounter(root fs.FS, filename, key string) (uint64, bool) {
	raw, err := fs.ReadFile(root, filename)
	if err != nil {
		return 0, false
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == key {
			value, err := strconv.ParseUint(fields[1], 10, 64)
			return value, err == nil
		}
	}
	return 0, false
}

func readValue(root fs.FS, filename string, unlimited bool) (uint64, bool) {
	raw, err := fs.ReadFile(root, filename)
	if err != nil {
		return 0, false
	}
	field := strings.TrimSpace(string(raw))
	if unlimited && field == "max" {
		return 0, true
	}
	value, err := strconv.ParseUint(field, 10, 64)
	return value, err == nil
}
