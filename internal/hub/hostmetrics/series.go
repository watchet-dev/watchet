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

// bucketAxis is the regular time axis of the tiers without raw rows: every bucket of the range (S3-API-7).
type bucketAxis struct {
	res            resolution
	step           int64
	start          int64
	tsMS           []int64
	fromSec, toSec int64
}

func (s *Service) bucketAxis(ctx context.Context, scope serverScope, query SeriesQuery,
	base func(resolution, serverConfig) int64,
) (bucketAxis, error) {
	cfg, err := readServer(ctx, s.db.Reader(), scope)
	if err != nil {
		return bucketAxis{}, err
	}
	res, err := s.selectTier(ctx, query, true)
	if err != nil {
		return bucketAxis{}, err
	}
	step := bucketSize(query.From, query.To, base(res, cfg))
	ms := step * 1000
	start, end := divFloor(query.From, ms), divCeil(query.To, ms)
	if start < math.MinInt64/ms {
		return bucketAxis{}, ErrQuery
	}
	axis := bucketAxis{res: res, step: step, start: start, tsMS: make([]int64, 0, end-start)}
	for i := start; i < end; i++ {
		axis.tsMS = append(axis.tsMS, i*ms)
	}
	axis.fromSec, axis.toSec, err = s.seriesBounds(ctx, res, query)
	return axis, err
}

func (s *Service) DiskSeries(ctx context.Context, workspace, id string, query SeriesQuery) (DiskSeriesResult, error) {
	scope := serverScope{workspace: workspace, id: id}
	axis, err := s.bucketAxis(ctx, scope, query, tierStep)
	if err != nil {
		return DiskSeriesResult{}, err
	}
	rows, err := readDiskBuckets(ctx, s.db.Reader(), scope, axis.res, axis.fromSec, axis.toSec, axis.step)
	if err != nil {
		return DiskSeriesResult{}, err
	}
	result := DiskSeriesResult{Res: axis.res.label(), Step: axis.step, TSMS: axis.tsMS, Mounts: make(map[string]MountSeries)}
	for _, row := range rows {
		arr, ok := result.Mounts[row.mount]
		if !ok {
			n := len(result.TSMS)
			arr = MountSeries{make([]*float64, n), make([]*float64, n), make([]*float64, n), make([]*float64, n)}
		}
		i := row.ts/axis.step - axis.start
		arr.Used[i], arr.Total[i], arr.Pct[i], arr.PctMax[i] = &row.used, &row.total, &row.pct, &row.pctMax
		result.Mounts[row.mount] = arr
	}
	return result, nil
}

type TempSeriesResult struct {
	Res     string                  `json:"res"`
	Step    int64                   `json:"step_s"`
	TSMS    []int64                 `json:"ts_ms"`
	Sensors map[string]SensorSeries `json:"sensors"`
}

type SensorSeries struct {
	Kind string     `json:"kind"`
	Avg  []*float64 `json:"avg"`
	Max  []*float64 `json:"max"`
}

// TempSeries returns the temperatures of a server's sensors on the axis of the disk series (S3-API-11).
func (s *Service) TempSeries(ctx context.Context, workspace, id string, query SeriesQuery) (TempSeriesResult, error) {
	scope := serverScope{workspace: workspace, id: id}
	axis, err := s.bucketAxis(ctx, scope, query, tierStep)
	if err != nil {
		return TempSeriesResult{}, err
	}
	rows, err := readTempBuckets(ctx, s.db.Reader(), scope, axis.res, axis.fromSec, axis.toSec, axis.step)
	if err != nil {
		return TempSeriesResult{}, err
	}
	result := TempSeriesResult{Res: axis.res.label(), Step: axis.step, TSMS: axis.tsMS, Sensors: make(map[string]SensorSeries)}
	for _, row := range rows {
		series, ok := result.Sensors[row.sensor]
		if !ok {
			series = SensorSeries{row.kind, make([]*float64, len(result.TSMS)), make([]*float64, len(result.TSMS))}
			result.Sensors[row.sensor] = series
		}
		i := row.ts/axis.step - axis.start
		series.Avg[i], series.Max[i] = &row.avg, &row.max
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
	if slices.Contains(ids, "") {
		return nil, ErrQuery
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	lines, err := readSparklines(ctx, s.db.Reader(), workspace, ids, from, to)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Sparkline, len(ids))
	for _, id := range ids {
		rows := lines[id]
		line := Sparkline{TSMS: make([]int64, 0, len(rows)), CPU: make([]*float64, 0, len(rows))}
		for _, row := range rows {
			line.TSMS = append(line.TSMS, row.ts*1000)
			line.CPU = append(line.CPU, row.cpu)
		}
		out[id] = line
	}
	return out, nil
}
