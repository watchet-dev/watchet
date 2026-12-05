package hostmetrics

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/settings"
)

var ErrQuery = errors.New("invalid metrics query")

var seriesFields = []string{
	"cpu", "cpu_max", "load1", "load5", "load15", "mem_used", "mem_used_max", "mem_total", "mem_cached",
	"swap_used", "swap_total", "net_rx", "net_tx", "disk_read", "disk_write", "uptime_s",
}

type SeriesQuery struct {
	From, To int64
	Res      string
	Fields   []string
}

type SeriesResult struct {
	Res    string                `json:"res"`
	Step   int64                 `json:"step_s"`
	TSMS   []int64               `json:"ts_ms"`
	Series map[string][]*float64 `json:"series"`
}

type DiskSeriesResult struct {
	Res    string                 `json:"res"`
	Step   int64                  `json:"step_s"`
	TSMS   []int64                `json:"ts_ms"`
	Mounts map[string]MountSeries `json:"mounts"`
}

type MountSeries struct {
	Used   []*float64 `json:"used"`
	Total  []*float64 `json:"total"`
	Pct    []*float64 `json:"pct"`
	PctMax []*float64 `json:"pct_max"`
}

func (r resolution) label() string { return [...]string{"raw", "1m", "1h"}[r] }

func (s *Service) selectTier(ctx context.Context, query SeriesQuery, disk bool) (resolution, error) {
	const maxSpan = int64(400 * 24 * time.Hour / time.Millisecond)
	if query.From >= query.To || query.To >= math.MinInt64+maxSpan && query.From < query.To-maxSpan {
		return raw, ErrQuery
	}
	switch query.Res {
	case "raw":
		if disk {
			return raw, ErrQuery
		}
		return raw, nil
	case "1m":
		return minute, nil
	case "1h":
		return hour, nil
	case "", "auto":
	default:
		return raw, ErrQuery
	}
	prefs, err := settings.Get(ctx, s.db.Reader())
	if err != nil {
		return raw, err
	}
	now := s.clock.Now()
	span := query.To - query.From
	if !disk && span <= (6*time.Hour).Milliseconds() && query.From >= now.Add(-time.Duration(prefs.RetentionRawH)*time.Hour).UnixMilli() {
		return raw, nil
	}
	if span <= (7*24*time.Hour).Milliseconds() && query.From >= now.AddDate(0, 0, -prefs.Retention1mD).UnixMilli() {
		return minute, nil
	}
	return hour, nil
}

func divFloor(value, step int64) int64 {
	q := value / step
	if value%step < 0 {
		q--
	}
	return q
}

func divCeil(value, step int64) int64 {
	q := value / step
	if value%step > 0 {
		q++
	}
	return q
}

func bucketSize(from, to, base int64) int64 {
	step := base * 1000
	multiplier := max(1, divCeil(to-from, 1000*step))
	for divCeil(to, step*multiplier)-divFloor(from, step*multiplier) > 1000 {
		multiplier++
	}
	return base * multiplier
}

func tierStep(res resolution, cfg serverConfig) int64 {
	return [...]int64{int64(cfg.sampleInterval), 60, 3600}[res]
}

func (s *Service) seriesBounds(ctx context.Context, res resolution, query SeriesQuery) (int64, int64, error) {
	q := s.db.Reader()
	from, to := divCeil(query.From, 1000), divCeil(query.To, 1000)
	switch res {
	case minute:
		state, err := readState(ctx, q)
		return from, min(to, state.minuteDone+1), err
	case hour:
		mark, err := metricsWatermark(ctx, q)
		return from, min(to, mark+1), err
	}
	return from, to, nil
}

func (s *Service) Series(ctx context.Context, workspace, id string, query SeriesQuery) (SeriesResult, error) {
	scope := serverScope{workspace: workspace, id: id}
	cfg, err := readServer(ctx, s.db.Reader(), scope)
	if err != nil {
		return SeriesResult{}, err
	}
	res, err := s.selectTier(ctx, query, false)
	if err != nil {
		return SeriesResult{}, err
	}
	fields := query.Fields
	if len(fields) == 0 {
		fields = seriesFields
	}
	result := SeriesResult{
		Res: res.label(), Step: bucketSize(query.From, query.To, tierStep(res, cfg)),
		TSMS: []int64{}, Series: make(map[string][]*float64, len(fields)),
	}
	for _, field := range fields {
		if !slices.Contains(seriesFields, field) {
			return SeriesResult{}, ErrQuery
		}
		result.Series[field] = []*float64{}
	}
	from, to, err := s.seriesBounds(ctx, res, query)
	if err != nil {
		return SeriesResult{}, err
	}
	rows, err := readBuckets(ctx, s.db.Reader(), scope, res, from, to, result.Step)
	if err != nil {
		return SeriesResult{}, err
	}
	for i, row := range rows {
		if i > 0 && row.ts-rows[i-1].ts > 2*result.Step {
			result.TSMS = append(result.TSMS, (rows[i-1].ts+result.Step)*1000)
			for field, values := range result.Series {
				result.Series[field] = append(values, nil)
			}
		}
		result.TSMS = append(result.TSMS, row.ts*1000)
		if res == raw && result.Step == int64(cfg.sampleInterval) {
			row.values[1], row.values[6] = nil, nil
		}
		for j, field := range seriesFields {
			if values, ok := result.Series[field]; ok {
				result.Series[field] = append(values, row.values[j])
			}
		}
	}
	return result, nil
}

func (s *Service) DiskSeries(ctx context.Context, workspace, id string, query SeriesQuery) (DiskSeriesResult, error) {
	scope := serverScope{workspace: workspace, id: id}
	cfg, err := readServer(ctx, s.db.Reader(), scope)
	if err != nil {
		return DiskSeriesResult{}, err
	}
	res, err := s.selectTier(ctx, query, true)
	if err != nil {
		return DiskSeriesResult{}, err
	}
	step := bucketSize(query.From, query.To, tierStep(res, cfg))
	ms := step * 1000
	start, end := divFloor(query.From, ms), divCeil(query.To, ms)
	if start < math.MinInt64/ms {
		return DiskSeriesResult{}, ErrQuery
	}
	result := DiskSeriesResult{Res: res.label(), Step: step, TSMS: make([]int64, 0, end-start), Mounts: make(map[string]MountSeries)}
	for i := start; i < end; i++ {
		result.TSMS = append(result.TSMS, i*ms)
	}
	from, to, err := s.seriesBounds(ctx, res, query)
	if err != nil {
		return DiskSeriesResult{}, err
	}
	rows, err := readDiskBuckets(ctx, s.db.Reader(), scope, res, from, to, step)
	if err != nil {
		return DiskSeriesResult{}, err
	}
	for _, row := range rows {
		arr, ok := result.Mounts[row.mount]
		if !ok {
			n := len(result.TSMS)
			arr = MountSeries{make([]*float64, n), make([]*float64, n), make([]*float64, n), make([]*float64, n)}
		}
		i := row.ts/step - start
		arr.Used[i], arr.Total[i], arr.Pct[i], arr.PctMax[i] = &row.used, &row.total, &row.pct, &row.pctMax
		result.Mounts[row.mount] = arr
	}
	return result, nil
}

type Sparkline struct {
	TSMS []int64    `json:"ts_ms"`
	CPU  []*float64 `json:"cpu"`
}

func (s *Service) Sparklines(ctx context.Context, workspace string, ids []string, minutes int) (map[string]Sparkline, error) {
	if len(ids) == 0 || len(ids) > 100 || minutes < 10 || minutes > 1440 {
		return nil, ErrQuery
	}
	now := s.clock.Now()
	from, to, err := s.seriesBounds(ctx, minute, SeriesQuery{From: now.Add(-time.Duration(minutes) * time.Minute).UnixMilli(), To: now.UnixMilli()})
	if err != nil {
		return nil, err
	}
	out := make(map[string]Sparkline, len(ids))
	q := s.db.Reader()
	for _, id := range ids {
		if id == "" {
			return nil, ErrQuery
		}
		scope := serverScope{workspace: workspace, id: id}
		if _, err := readServer(ctx, q, scope); err != nil {
			return nil, err
		}
		rows, err := readSparkline(ctx, q, scope, from, to)
		if err != nil {
			return nil, err
		}
		line := Sparkline{TSMS: make([]int64, 0, len(rows)), CPU: make([]*float64, 0, len(rows))}
		for _, row := range rows {
			line.TSMS = append(line.TSMS, row.ts*1000)
			line.CPU = append(line.CPU, row.cpu)
		}
		out[id] = line
	}
	return out, nil
}
