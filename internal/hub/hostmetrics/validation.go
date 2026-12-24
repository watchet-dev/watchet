package hostmetrics

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/proto"
)

const (
	maxNumber = 1 << 53
	// maxDiskBytes keeps the hourly disk sums within SQLite's integers. A larger mount is left out of its sample.
	maxDiskBytes = 1 << 50
)

type observedDisk struct {
	Mount              string
	Used, Avail, Total *int64
	InodesPct          *float64
}

// diskJSON has unsigned sizes: an agent sends what statfs reports, up to the whole 64 bits.
type diskJSON struct {
	Mount     string   `json:"mount"`
	Used      *uint64  `json:"used"`
	Avail     *uint64  `json:"avail"`
	Total     *uint64  `json:"total"`
	InodesPct *float64 `json:"inodes_pct"`
}

type dockerState struct {
	State     string `json:"state"`
	Error     string `json:"error"`
	Truncated bool   `json:"truncated"`
}

type observedContainer struct {
	Name     string   `json:"name"`
	Image    string   `json:"image"`
	State    string   `json:"state"`
	CPU      *float64 `json:"cpu"`
	MemUsed  *int64   `json:"mem_used"`
	MemLimit *int64   `json:"mem_limit"`
}

type sample struct {
	metricRow
	disks      []observedDisk
	partial    bool
	docker     *dockerState
	containers []observedContainer
	temps      []observedTemp
}

type metricsMessage struct {
	replay  bool
	samples []sample
}

type sampleJSONFields struct {
	TS   int64      `json:"ts"`
	CPU  *float64   `json:"cpu"`
	Load []*float64 `json:"load"`
	Mem  *struct {
		Used, Total, Cached *int64
	} `json:"mem"`
	Swap *struct {
		Used, Total *int64
	} `json:"swap"`
	Net *struct {
		RX, TX *float64
	} `json:"net"`
	IO *struct {
		Read, Write *float64
	} `json:"diskio"`
	Uptime     *int64          `json:"uptime_s"`
	Disks      json.RawMessage `json:"disks"`
	Partial    json.RawMessage `json:"disks_partial"`
	Docker     json.RawMessage `json:"docker"`
	Containers json.RawMessage `json:"containers"`
	Temps      json.RawMessage `json:"temps"`
}

// maxSamples is the most samples of one metrics message.
const maxSamples = 100

func decodeMetrics(raw []byte) (metricsMessage, error) {
	var input struct {
		Replay  *bool
		Samples json.RawMessage
	}
	if len(raw) > 256<<10 || json.Unmarshal(raw, &input) != nil || input.Replay == nil || len(input.Samples) == 0 {
		return metricsMessage{}, gateway.ErrBadMessage
	}
	samples, err := proto.DecodeList[sampleJSONFields](input.Samples, maxSamples)
	if err != nil || len(samples) == 0 || len(samples) > maxSamples {
		return metricsMessage{}, gateway.ErrBadMessage
	}
	message := metricsMessage{replay: *input.Replay, samples: make([]sample, 0, len(samples))}
	var previous int64
	for i, fields := range samples {
		if fields.TS <= previous || fields.TS > maxNumber {
			return metricsMessage{}, gateway.ErrBadMessage
		}
		item, ok := fields.parse(!message.replay && i == len(input.Samples)-1)
		if !ok {
			return metricsMessage{}, gateway.ErrBadMessage
		}
		previous = item.ts
		message.samples = append(message.samples, item)
	}
	return message, nil
}

func (input sampleJSONFields) parse(allowDocker bool) (sample, bool) {
	r := metricRow{ts: input.TS, cpu: input.CPU, uptime: input.Uptime}
	if input.Load != nil {
		if len(input.Load) != 3 || input.Load[0] == nil || input.Load[1] == nil || input.Load[2] == nil {
			return sample{}, false
		}
		r.load1, r.load5, r.load15 = input.Load[0], input.Load[1], input.Load[2]
	}
	if input.Mem != nil {
		r.memUsed, r.memTotal, r.memCached = input.Mem.Used, input.Mem.Total, input.Mem.Cached
	}
	if input.Swap != nil {
		r.swapUsed, r.swapTotal = input.Swap.Used, input.Swap.Total
	}
	if input.Net != nil {
		r.netRX, r.netTX = input.Net.RX, input.Net.TX
	}
	if input.IO != nil {
		r.diskRead, r.diskWrite = input.IO.Read, input.IO.Write
	}
	if !bounded(100, r.cpu) ||
		!bounded(maxNumber, r.load1, r.load5, r.load15, r.netRX, r.netTX, r.diskRead, r.diskWrite) ||
		!bounded(maxNumber, r.memUsed, r.memTotal, r.memCached, r.swapUsed, r.swapTotal, r.uptime) ||
		exceeds(r.memUsed, r.memTotal) || exceeds(r.swapUsed, r.swapTotal) {
		return sample{}, false
	}

	item := sample{metricRow: r}
	if len(input.Disks) > 0 {
		var ok bool
		if item.disks, ok = parseDisks(input.Disks); !ok {
			return sample{}, false
		}
	}
	if len(input.Partial) > 0 &&
		(item.disks == nil || isNull(input.Partial) || json.Unmarshal(input.Partial, &item.partial) != nil) {
		return sample{}, false
	}
	if len(input.Temps) > 0 {
		var ok bool
		if item.temps, ok = parseTemps(input.Temps); !ok {
			return sample{}, false
		}
	}
	if len(input.Docker) > 0 {
		if !allowDocker || json.Unmarshal(input.Docker, &item.docker) != nil || !validDocker(item.docker) {
			return sample{}, false
		}
	}
	if len(input.Containers) > 0 &&
		(item.docker == nil || item.docker.State != "ok" || isNull(input.Containers) ||
			json.Unmarshal(input.Containers, &item.containers) != nil || !validContainers(item.containers)) {
		return sample{}, false
	}
	return item, true
}

func isNull(raw []byte) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

func bounded[T int64 | float64](maxValue T, values ...*T) bool {
	for _, v := range values {
		if v != nil && (*v < 0 || *v > maxValue) {
			return false
		}
	}
	return true
}

func exceeds(a, b *int64) bool { return a != nil && b != nil && *a > *b }

// parseDisks reads the disks of a sample without the mounts over maxDiskBytes: one of them must not cost the sample
// its other disks.
func parseDisks(raw []byte) ([]observedDisk, bool) {
	var input []diskJSON
	if json.Unmarshal(raw, &input) != nil || input == nil || len(input) > 64 {
		return nil, false
	}
	disks := make([]observedDisk, 0, len(input))
	seen := make(map[string]bool, len(input))
	for _, disk := range input {
		if len(disk.Mount) > 128 || !strings.HasPrefix(disk.Mount, "/") || seen[disk.Mount] ||
			disk.Used == nil || disk.Avail == nil || disk.Total == nil || !bounded(100, disk.InodesPct) {
			return nil, false
		}
		seen[disk.Mount] = true
		used, okUsed := diskBytes(*disk.Used)
		avail, okAvail := diskBytes(*disk.Avail)
		total, okTotal := diskBytes(*disk.Total)
		if !okUsed || !okAvail || !okTotal {
			continue
		}
		if 100*(used+avail) > 101*total {
			return nil, false
		}
		disks = append(disks, observedDisk{Mount: disk.Mount, Used: &used, Avail: &avail, Total: &total, InodesPct: disk.InodesPct})
	}
	return disks, true
}

func diskBytes(n uint64) (int64, bool) {
	if n > maxDiskBytes {
		return 0, false
	}
	return int64(n), true
}

func validDocker(d *dockerState) bool {
	if d == nil {
		return false
	}
	switch d.State {
	case "ok":
		return d.Error == ""
	case "unavailable":
		switch d.Error {
		case "docker: socket not found", "docker: permission denied", "docker: timeout", "docker: bad response":
			return true
		}
	}
	return false
}

func validContainers(containers []observedContainer) bool {
	if len(containers) > 50 {
		return false
	}
	seen := make(map[string]bool, len(containers))
	for _, c := range containers {
		if len(c.Name) == 0 || len(c.Name) > 128 || len(c.Image) > 256 || seen[c.Name] ||
			!bounded(100, c.CPU) || !bounded(maxNumber, c.MemUsed, c.MemLimit) {
			return false
		}
		switch c.State {
		case "created", "running", "paused", "restarting", "removing", "exited", "dead":
		default:
			return false
		}
		seen[c.Name] = true
	}
	return true
}
