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
	// incomplete is set when the hub left out a listed container, so that it does not count as removed.
	incomplete bool
	// gone names containers that were removed, for a list that is cut and cannot show it.
	gone []string
}

type observedContainer struct {
	Name     string   `json:"name"`
	Image    string   `json:"image"`
	State    string   `json:"state"`
	CPU      *float64 `json:"cpu"`
	MemUsed  *int64   `json:"mem_used"`
	MemLimit *int64   `json:"mem_limit"`
	Ran      bool     `json:"ran"`
}

type sample struct {
	metricRow
	disks      []observedDisk
	partial    bool
	docker     *dockerState
	containers []observedContainer
	temps      []observedTemp
	fans       []observedFan
}

type metricsMessage struct {
	replay  bool
	samples []sample
	// odd names the parts of the samples that were left out or changed because the hub cannot read them.
	odd map[string]bool
}

// sampleJSONFields keeps every part raw, so that one the hub cannot read costs the sample only that part.
type sampleJSONFields struct {
	TS         int64           `json:"ts"`
	CPU        json.RawMessage `json:"cpu"`
	Load       json.RawMessage `json:"load"`
	Mem        json.RawMessage `json:"mem"`
	Swap       json.RawMessage `json:"swap"`
	Net        json.RawMessage `json:"net"`
	IO         json.RawMessage `json:"diskio"`
	Uptime     json.RawMessage `json:"uptime_s"`
	Disks      json.RawMessage `json:"disks"`
	Partial    json.RawMessage `json:"disks_partial"`
	Docker     json.RawMessage `json:"docker"`
	Containers json.RawMessage `json:"containers"`
	Temps      json.RawMessage `json:"temps"`
	Fans       json.RawMessage `json:"fans"`
}

// maxSamples is the most samples of one metrics message.
const maxSamples = 100

// decodeMetrics refuses only a message whose samples cannot be told apart. An odd value is left out alone: agents and
// hub are updated independently, and a server must not look offline because of one word its hub does not know (S3-ING-1).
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
	message := metricsMessage{replay: *input.Replay, samples: make([]sample, 0, len(samples)), odd: make(map[string]bool)}
	var previous int64
	for i, fields := range samples {
		if fields.TS <= previous || fields.TS > maxNumber {
			return metricsMessage{}, gateway.ErrBadMessage
		}
		previous = fields.TS
		message.samples = append(message.samples, fields.parse(!message.replay && i == len(samples)-1, message.odd))
	}
	return message, nil
}

func (input sampleJSONFields) parse(allowDocker bool, odd map[string]bool) sample {
	r := metricRow{ts: input.TS}
	r.cpu = part(input.CPU, "cpu", odd, func(v float64) bool { return bounded(100, &v) })
	if load := part(input.Load, "load", odd, func(v []*float64) bool {
		return len(v) == 3 && v[0] != nil && v[1] != nil && v[2] != nil && bounded(maxNumber, v...)
	}); load != nil {
		r.load1, r.load5, r.load15 = (*load)[0], (*load)[1], (*load)[2]
	}
	type memory struct{ Used, Total, Cached *int64 }
	if mem := part(input.Mem, "mem", odd, func(v memory) bool {
		return bounded(maxNumber, v.Used, v.Total, v.Cached) && !exceeds(v.Used, v.Total)
	}); mem != nil {
		r.memUsed, r.memTotal, r.memCached = mem.Used, mem.Total, mem.Cached
	}
	type swap struct{ Used, Total *int64 }
	if mem := part(input.Swap, "swap", odd, func(v swap) bool {
		return bounded(maxNumber, v.Used, v.Total) && !exceeds(v.Used, v.Total)
	}); mem != nil {
		r.swapUsed, r.swapTotal = mem.Used, mem.Total
	}
	type network struct{ RX, TX *float64 }
	if net := part(input.Net, "net", odd, func(v network) bool { return bounded(maxNumber, v.RX, v.TX) }); net != nil {
		r.netRX, r.netTX = net.RX, net.TX
	}
	type diskIO struct{ Read, Write *float64 }
	if io := part(input.IO, "diskio", odd, func(v diskIO) bool { return bounded(maxNumber, v.Read, v.Write) }); io != nil {
		r.diskRead, r.diskWrite = io.Read, io.Write
	}
	r.uptime = part(input.Uptime, "uptime_s", odd, func(v int64) bool { return bounded(maxNumber, &v) })

	item := sample{metricRow: r, temps: parseTemps(input.Temps, odd), fans: parseFans(input.Fans, odd)}
	item.disks, item.partial = parseDisks(input.Disks, odd)
	partial := part(input.Partial, "disks_partial", odd, func(bool) bool { return true })
	item.partial = item.disks != nil && (item.partial || partial != nil && *partial)
	if !allowDocker {
		if len(input.Docker) > 0 || len(input.Containers) > 0 {
			odd["docker"] = true
		}
		return item
	}
	if item.docker = parseDocker(input.Docker, odd); item.docker != nil && item.docker.State == "ok" {
		item.containers, item.docker.incomplete = parseContainers(input.Containers, odd)
	} else if len(input.Containers) > 0 {
		odd["containers"] = true
	}
	return item
}

// part decodes one part of a sample, nil when the agent did not measure it. One of another type or outside its range is
// left out in the same way and named in odd.
func part[T any](raw []byte, name string, odd map[string]bool, valid func(T) bool) *T {
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var value T
	if json.Unmarshal(raw, &value) != nil || !valid(value) {
		odd[name] = true
		return nil
	}
	return &value
}

// list decodes a part that is a list and calls add for each entry, at most limit. It reports whether the part is a list
// and whether an entry was left out: one that cannot be decoded, that add refuses, or past the limit.
func list[T any](raw []byte, name string, limit int, odd map[string]bool, add func(T) bool) (ok, incomplete bool) {
	if len(raw) == 0 || isNull(raw) {
		return false, false
	}
	entries, err := proto.DecodeList[json.RawMessage](raw, limit)
	if err != nil {
		odd[name] = true
		return false, false
	}
	incomplete = len(entries) > limit
	for _, entry := range entries[:min(limit, len(entries))] {
		var value T
		if json.Unmarshal(entry, &value) != nil || !add(value) {
			incomplete = true
		}
	}
	if incomplete {
		odd[name] = true
	}
	return true, incomplete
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

// parseDisks reads the disks of a sample; partial means that an odd one was left out. A mount over maxDiskBytes is left
// out too, but it is a normal state of network file systems and does not make the sample partial.
func parseDisks(raw []byte, odd map[string]bool) (disks []observedDisk, partial bool) {
	disks = []observedDisk{}
	seen := make(map[string]bool)
	ok, partial := list(raw, "disks", 64, odd, func(disk diskJSON) bool {
		if len(disk.Mount) > 128 || !strings.HasPrefix(disk.Mount, "/") || seen[disk.Mount] ||
			disk.Used == nil || disk.Avail == nil || disk.Total == nil {
			return false
		}
		seen[disk.Mount] = true
		used, okUsed := diskBytes(*disk.Used)
		avail, okAvail := diskBytes(*disk.Avail)
		total, okTotal := diskBytes(*disk.Total)
		if !okUsed || !okAvail || !okTotal {
			return true
		}
		if 100*(used+avail) > 101*total {
			return false
		}
		if !bounded(100, disk.InodesPct) {
			disk.InodesPct, odd["inodes_pct"] = nil, true
		}
		disks = append(disks, observedDisk{Mount: disk.Mount, Used: &used, Avail: &avail, Total: &total, InodesPct: disk.InodesPct})
		return true
	})
	if !ok {
		return nil, false
	}
	return disks, partial
}

func diskBytes(n uint64) (int64, bool) {
	if n > maxDiskBytes {
		return 0, false
	}
	return int64(n), true
}

// dockerFailed is the error text for one the hub does not know.
const dockerFailed = "docker: bad response"

func parseDocker(raw []byte, odd map[string]bool) *dockerState {
	docker := part(raw, "docker", odd, func(d dockerState) bool { return d.State == "ok" || d.State == "unavailable" })
	if docker == nil {
		return nil
	}
	if docker.State == "ok" {
		docker.Error = ""
		if removed := part(raw, "docker", odd, func(d struct{ Gone []string }) bool { return len(d.Gone) <= 50 }); removed != nil {
			docker.gone = removed.Gone
		}
		return docker
	}
	switch docker.Error {
	case "docker: socket not found", "docker: permission denied", "docker: timeout", dockerFailed:
	default:
		docker.Error, odd["docker"] = dockerFailed, true
	}
	return docker
}

func parseContainers(raw []byte, odd map[string]bool) (containers []observedContainer, incomplete bool) {
	containers = []observedContainer{}
	seen := make(map[string]bool)
	ok, incomplete := list(raw, "containers", maxContainers, odd, func(c observedContainer) bool {
		if len(c.Name) == 0 || len(c.Name) > 128 || seen[c.Name] {
			return false
		}
		switch c.State {
		case "created", "running", "paused", "restarting", "removing", "exited", "dead":
		default:
			return false
		}
		seen[c.Name] = true
		if len(c.Image) > 256 {
			c.Image, odd["container image"] = "", true
		}
		if !bounded(100, c.CPU) {
			c.CPU, odd["container cpu"] = nil, true
		}
		if !bounded(maxNumber, c.MemUsed, c.MemLimit) {
			c.MemUsed, c.MemLimit, odd["container memory"] = nil, nil, true
		}
		containers = append(containers, c)
		return true
	})
	// Without a readable list nothing is known about the containers, so none of them counts as removed.
	if !ok {
		return nil, true
	}
	return containers, incomplete
}
