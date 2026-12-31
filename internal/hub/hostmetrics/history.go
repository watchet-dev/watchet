package hostmetrics

import (
	"context"
	"maps"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// maxContainers is the most containers of one observation, and of one minute of a server's history.
const maxContainers = 50

// containerMinute names the containers in the history of one minute: it bounds the rows of a server which sends other
// names with every message (S25-CH-2).
type containerMinute struct {
	ts    int64
	names map[string]bool
}

func (m containerMinute) clone() containerMinute { return containerMinute{m.ts, maps.Clone(m.names)} }

// admit reports whether the history takes a container in this minute. A minute before the newest one is over.
func (m *containerMinute) admit(ts int64, name string) bool {
	if ts < m.ts {
		return false
	}
	if ts > m.ts || m.names == nil {
		*m = containerMinute{ts, make(map[string]bool)}
	}
	if !m.names[name] && len(m.names) >= maxContainers {
		return false
	}
	m.names[name] = true
	return true
}

// containerSums is one row of the container history: sums and counts, so that merged minutes stay exact.
type containerSums struct {
	ts           int64
	container    string
	cpuSum       float64
	cpuMax       float64
	cpuN         int64
	memSum       int64
	memMax, memN int64
}

// recordContainers adds the newest observation of a live message to the minute rows.
func recordContainers(ctx context.Context, tx *db.Tx, scope serverScope, minute *containerMinute, obs sample) error {
	ts := minuteStart(obs.ts)
	for _, c := range obs.containers {
		row := containerSums{ts: ts, container: c.Name}
		if c.CPU != nil {
			row.cpuSum, row.cpuMax, row.cpuN = *c.CPU, *c.CPU, 1
		}
		// The limit of a disk also keeps the hourly memory sums within SQLite's integers.
		if c.MemUsed != nil && *c.MemUsed <= maxDiskBytes {
			row.memSum, row.memMax, row.memN = *c.MemUsed, *c.MemUsed, 1
		}
		if row.cpuN+row.memN == 0 || !minute.admit(ts, c.Name) {
			continue
		}
		if err := mergeContainerMinute(ctx, tx, scope, row); err != nil {
			return err
		}
	}
	return nil
}

// ContainerSeriesResult is the history of one container; CPU in percent of the whole host, memory in bytes.
type ContainerSeriesResult struct {
	Res    string     `json:"res"`
	Step   int64      `json:"step_s"`
	TSMS   []int64    `json:"ts_ms"`
	CPU    []*float64 `json:"cpu"`
	CPUMax []*float64 `json:"cpu_max"`
	Mem    []*float64 `json:"mem"`
	MemMax []*float64 `json:"mem_max"`
}

// containerStep is tierStep for values that come once per message, with its newest sample: these are at most the send
// interval apart, rounded up to whole sample intervals. A shorter step would leave gaps, where a chart draws no line.
func containerStep(res resolution, cfg serverConfig) int64 {
	if res == minute {
		send, sample := int64(cfg.sendInterval), int64(cfg.sampleInterval)
		return divCeil(divCeil(send, sample)*sample, 60) * 60
	}
	return tierStep(res, cfg)
}

// ContainerSeries reads the history of one container. A name without any gives a result without values.
func (s *Service) ContainerSeries(ctx context.Context, workspace, id, name string, query SeriesQuery) (ContainerSeriesResult, error) {
	if name == "" || len(name) > 128 {
		return ContainerSeriesResult{}, ErrQuery
	}
	scope := serverScope{workspace: workspace, id: id}
	axis, err := s.bucketAxis(ctx, scope, query, containerStep)
	if err != nil {
		return ContainerSeriesResult{}, err
	}
	rows, err := readContainerBuckets(ctx, s.db.Reader(), scope, name, axis)
	if err != nil {
		return ContainerSeriesResult{}, err
	}
	column := func() []*float64 { return make([]*float64, len(axis.tsMS)) }
	out := ContainerSeriesResult{Res: axis.res.label(), Step: axis.step, TSMS: axis.tsMS, CPU: column(), CPUMax: column(), Mem: column(), MemMax: column()}
	for _, row := range rows {
		i := row.ts/axis.step - axis.start
		out.CPU[i], out.CPUMax[i], out.Mem[i], out.MemMax[i] = row.cpu, row.cpuMax, row.mem, row.memMax
	}
	return out, nil
}
