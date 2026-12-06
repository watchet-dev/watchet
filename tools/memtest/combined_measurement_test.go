//go:build memtest

package memtest

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type combinedSample struct {
	at                                                      time.Time
	process                                                 int
	writes, writeSeconds, liveBusy, rss, queue, drift, free float64
	wal, size                                               int64
	taskAt                                                  int64
	taskSeconds                                             float64
	taskOK                                                  bool
}

type writeDelta struct{ writes, seconds float64 }

type combinedMeasurements struct {
	start, end                       time.Time
	previous                         *combinedSample
	excluded                         bool
	minutes                          map[time.Time]writeDelta
	busy, minFree, rss, queue, drift float64
	wal, startSize, endSize          int64
	taskAt                           int64
	taskSeconds                      float64
	taskOK                           bool
}

func (m *combinedMeasurements) observe(s combinedSample, exclude bool) {
	m.rss, m.wal = max(m.rss, s.rss), max(m.wal, s.wal)
	m.endSize = s.size
	if m.previous == nil {
		m.minFree, m.startSize = s.free, s.size
	} else {
		m.minFree = min(m.minFree, s.free)
		previous := m.previous
		restarted := s.process != previous.process || s.liveBusy < previous.liveBusy || s.writes < previous.writes ||
			s.writeSeconds < previous.writeSeconds
		if restarted {
			m.busy += s.liveBusy
		} else {
			m.busy += s.liveBusy - previous.liveBusy
		}
		if !exclude && !m.excluded && !restarted {
			if m.minutes == nil {
				m.minutes = make(map[time.Time]writeDelta)
			}
			minute := s.at.Add(-time.Nanosecond).Truncate(time.Minute)
			delta := m.minutes[minute]
			delta.writes += s.writes - previous.writes
			delta.seconds += s.writeSeconds - previous.writeSeconds
			m.minutes[minute] = delta
		}
	}
	if !exclude {
		m.queue = max(m.queue, s.queue)
		m.drift = max(m.drift, s.drift)
	}
	taskAt := time.UnixMilli(s.taskAt)
	hourly := m.start.Add(5 * time.Minute)
	if !taskAt.Before(hourly) && taskAt.Before(m.end) && m.taskAt == 0 {
		m.taskAt, m.taskSeconds, m.taskOK = s.taskAt, s.taskSeconds, s.taskOK
	}
	m.previous = &s
	m.excluded = exclude
}

func (m *combinedMeasurements) growth() int64 { return m.endSize - m.startSize }

func (m *combinedMeasurements) maxMeanWrite() float64 {
	var worst float64
	for _, minute := range m.minutes {
		if minute.writes > 0 {
			worst = max(worst, minute.seconds/minute.writes)
		}
	}
	return worst
}

func readCombinedSample(t *testing.T, body, dataDir string, at time.Time, process int) combinedSample {
	t.Helper()
	read := func(metric string) float64 {
		t.Helper()
		return readSiteMetric(t, body, metric)
	}
	size, wal := stage3DataSize(t, dataDir)
	return combinedSample{
		at: at, process: process,
		writes: read("watchet_db_write_seconds_count"), writeSeconds: read("watchet_db_write_seconds_sum"),
		liveBusy: read(`watchet_metrics_busy_total{queue="live"}`), rss: read("watchet_process_resident_memory_bytes"),
		queue: read(`watchet_db_write_queue{priority="normal"}`) + read(`watchet_db_write_queue{priority="low"}`),
		drift: read(`watchet_check_drift_seconds{quantile="0.99"}`), free: read("watchet_disk_free_bytes"),
		size: size, wal: wal, taskAt: int64(read("watchet_metrics_task_started_ms")),
		taskSeconds: read("watchet_metrics_task_seconds"), taskOK: read(`watchet_metrics_task_result{result="ok"}`) == 1,
	}
}

func stage3DataSize(t *testing.T, dir string) (size, wal int64) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil || entry.IsDir() {
			return err
		}
		stat, err := entry.Info()
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		size += stat.Size()
		if strings.HasSuffix(path, "watchet.db-wal") {
			wal = stat.Size()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return size, wal
}

func nearestRank99(sorted []time.Duration) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	n := int(math.Ceil(0.99 * float64(len(sorted))))
	return sorted[n-1]
}

func (m *combinedMeasurements) report(t *testing.T, maximum bool, ackCount int, latency time.Duration, falseIncidents int) {
	t.Helper()
	rss, queue, write, drift, task := 60.0*mb, 50.0, .050, 1.0, 30.0
	if maximum {
		rss, queue, write, drift, task = 120*mb, 200, .100, 2, 60
	}
	check := func(label string, value, limit float64, unit string) {
		t.Helper()
		t.Logf("%s %.6g %s (limit %.6g)", label, value, unit, limit)
		if value > limit {
			t.Errorf("%s exceeded the provisional gate", label)
		}
	}
	check("Peak hub RSS", m.rss, rss, "bytes")
	check("Worst per-minute mean write", m.maxMeanWrite(), write, "s")
	check("Peak writer queue", m.queue, queue, "items")
	check("Live ack p99", latency.Seconds(), 7, "s")
	check("Worst sampled check drift p99", m.drift, drift, "s")
	check("Live busy replies", m.busy, 0, "")
	check("Peak WAL", float64(m.wal), 64<<20, "bytes")
	check("Hourly metrics task", m.taskSeconds, task, "s")
	check("Unexpected incidents", float64(falseIncidents), 0, "")
	t.Logf("Live ack count %d, minimum free space %.0f bytes, data directory growth %d bytes", ackCount, m.minFree, m.growth())
	t.Logf("Hourly run start %s, result ok=%t", time.UnixMilli(m.taskAt).UTC().Format(time.RFC3339), m.taskOK)
	if ackCount == 0 || m.taskAt == 0 || !m.taskOK || len(m.minutes) == 0 {
		t.Error("required load telemetry is incomplete")
	}
}
