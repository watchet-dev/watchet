package hostmetrics

import (
	"context"
	"sort"
)

type statusView struct {
	Status        string `json:"status"`
	StatusSinceMS *int64 `json:"status_since_ms"`
	LastSampleMS  *int64 `json:"last_sample_ms"`
	OfflineAfter  int    `json:"offline_after_s"`
	ReceivedMS    *int64 `json:"received_ms"`
	// ClockSkew is how many seconds the server's clock is ahead of the hub's (negative: behind) while the hub
	// discards its samples for it, else nil (S3-ING-11).
	ClockSkew *int64 `json:"clock_skew_s"`
}

type containerCounts struct {
	Running int `json:"running"`
	Down    int `json:"down"`
}

type liveItem struct {
	statusView
	CPU        *float64         `json:"cpu"`
	MemPct     *float64         `json:"mem_pct"`
	DiskMaxPct *float64         `json:"disk_max_pct"`
	Load1      *float64         `json:"load1"`
	Cores      *int64           `json:"cores"`
	Uptime     *int64           `json:"uptime_s"`
	CPUTemp    *float64         `json:"cpu_temp"`
	DiskTemp   *float64         `json:"disk_temp_max"`
	Containers *containerCounts `json:"containers"`
}

type LiveResult struct {
	Servers map[string]liveItem `json:"servers"`
}

type diskView struct {
	Mount     string   `json:"mount"`
	Used      int64    `json:"used"`
	Total     int64    `json:"total"`
	Avail     int64    `json:"avail"`
	Pct       float64  `json:"pct"`
	InodesPct *float64 `json:"inodes_pct"`
}
type containerView struct {
	Name        string   `json:"name"`
	Image       string   `json:"image"`
	State       string   `json:"state"`
	SeenRunning bool     `json:"seen_running"`
	DownSinceMS *int64   `json:"down_since_ms"`
	CPU         *float64 `json:"cpu"`
	MemUsed     *int64   `json:"mem_used"`
	MemLimit    *int64   `json:"mem_limit"`
}
type memoryView struct {
	Used   *int64   `json:"used"`
	Total  *int64   `json:"total"`
	Cached *int64   `json:"cached"`
	Pct    *float64 `json:"pct"`
}
type swapView struct {
	Used  *int64   `json:"used"`
	Total *int64   `json:"total"`
	Pct   *float64 `json:"pct"`
}
type (
	networkView struct {
		RX *float64 `json:"rx"`
		TX *float64 `json:"tx"`
	}
	ioView struct {
		Read  *float64 `json:"read"`
		Write *float64 `json:"write"`
	}
	sampleView struct {
		TSMS   int64       `json:"ts_ms"`
		CPU    *float64    `json:"cpu"`
		Load   [3]*float64 `json:"load"`
		Mem    memoryView  `json:"mem"`
		Swap   swapView    `json:"swap"`
		Net    networkView `json:"net"`
		DiskIO ioView      `json:"diskio"`
		Uptime *int64      `json:"uptime_s"`
	}
)

type LatestResult struct {
	statusView
	Sample     *sampleView     `json:"sample"`
	Disks      []diskView      `json:"disks"`
	Partial    bool            `json:"disks_partial"`
	Temps      []observedTemp  `json:"temps"`
	Fans       []observedFan   `json:"fans"`
	Docker     *dockerState    `json:"docker"`
	Containers []containerView `json:"containers"`
}

func (v serverView) statusFor(obs latestObservation) statusView {
	out := statusView{Status: v.status, StatusSinceMS: v.statusSince, LastSampleMS: v.lastSample, OfflineAfter: offlineAfter(v.send, v.sample)}
	if obs.sample.ts != 0 {
		out.ReceivedMS = &obs.receivedMS
	}
	if v.status == "online" {
		out.ClockSkew = obs.clockSkew
	}
	return out
}

func (s *Service) Live(ctx context.Context, workspace string) (LiveResult, error) {
	views, err := readServerViews(ctx, s.db.Reader(), workspace)
	if err != nil {
		return LiveResult{}, err
	}
	out := LiveResult{Servers: make(map[string]liveItem, len(views))}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, v := range views {
		obs := s.latest[v.id]
		item := liveItem{
			statusView: v.statusFor(obs), CPU: obs.sample.cpu, MemPct: obs.memPct(),
			DiskMaxPct: obs.diskMaxPct(), Load1: obs.sample.load1, Cores: v.cores, Uptime: obs.sample.uptime,
			CPUTemp: obs.maxTemp(tempCPU), DiskTemp: obs.maxTemp(tempDisk),
		}
		if v.docker {
			item.Containers = &containerCounts{v.running, v.down}
		}
		out.Servers[v.id] = item
	}
	return out, nil
}

func (s *Service) Latest(ctx context.Context, workspace, id string) (LatestResult, error) {
	scope := serverScope{workspace: workspace, id: id}
	q := s.db.Reader()
	view, err := readServerView(ctx, q, scope)
	if err != nil {
		return LatestResult{}, err
	}
	rows, err := readContainers(ctx, q, scope)
	if err != nil {
		return LatestResult{}, err
	}
	s.mu.RLock()
	obs := s.latest[id]
	s.mu.RUnlock()
	out := LatestResult{
		statusView: view.statusFor(obs), Docker: obs.docker, Partial: obs.disksPartial,
		Temps: append([]observedTemp{}, obs.temps...), Fans: append([]observedFan{}, obs.fans...),
		Disks: make([]diskView, 0, len(obs.disks)), Containers: make([]containerView, 0, len(rows)),
	}
	if r := obs.sample; r.ts != 0 {
		out.Sample = &sampleView{
			TSMS: r.ts * 1000, CPU: r.cpu, Load: [3]*float64{r.load1, r.load5, r.load15},
			Mem: memoryView{r.memUsed, r.memTotal, r.memCached, obs.memPct()}, Swap: swapView{r.swapUsed, r.swapTotal, pctOf(r.swapUsed, r.swapTotal)},
			Net: networkView{r.netRX, r.netTX}, DiskIO: ioView{r.diskRead, r.diskWrite}, Uptime: r.uptime,
		}
	}
	for _, disk := range obs.disks {
		out.Disks = append(out.Disks, diskView{disk.Mount, *disk.Used, *disk.Total, *disk.Avail, disk.pct(), disk.InodesPct})
	}
	byName := make(map[string]observedContainer, len(obs.containers))
	for _, container := range obs.containers {
		byName[container.Name] = container
	}
	for _, row := range rows {
		observation := byName[row.name]
		out.Containers = append(out.Containers, containerView{
			row.name, row.image, row.state, row.seenRunning,
			row.downSinceMS, observation.CPU, observation.MemUsed, observation.MemLimit,
		})
	}
	return out, nil
}

type DashboardCard struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Status     string   `json:"status"`
	CPU        *float64 `json:"cpu"`
	MemPct     *float64 `json:"mem_pct"`
	DiskMaxPct *float64 `json:"disk_max_pct"`
}

type dashboardResult struct {
	Total   int             `json:"total"`
	Online  int             `json:"online"`
	Offline int             `json:"offline"`
	Pending int             `json:"pending"`
	Cards   []DashboardCard `json:"cards"`
}

func (s *Service) Dashboard(ctx context.Context, workspace string) (any, error) {
	return s.dashboardSummary(ctx, workspace)
}

func (s *Service) dashboardSummary(ctx context.Context, workspace string) (dashboardResult, error) {
	views, err := readServerViews(ctx, s.db.Reader(), workspace)
	if err != nil {
		return dashboardResult{}, err
	}
	result := dashboardResult{Total: len(views), Cards: make([]DashboardCard, 0, len(views))}
	s.mu.RLock()
	for _, v := range views {
		switch v.status {
		case "online":
			result.Online++
		case "offline":
			result.Offline++
		case "pending":
			result.Pending++
		}
		obs := s.latest[v.id]
		result.Cards = append(result.Cards, DashboardCard{v.id, v.name, v.status, obs.sample.cpu, obs.memPct(), obs.diskMaxPct()})
	}
	s.mu.RUnlock()
	sort.SliceStable(result.Cards, func(i, j int) bool {
		a, b := result.Cards[i], result.Cards[j]
		if a.Status != b.Status {
			rank := map[string]int{"offline": 0, "online": 1, "pending": 2}
			return rank[a.Status] < rank[b.Status]
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	result.Cards = result.Cards[:min(100, len(result.Cards))]
	return result, nil
}
