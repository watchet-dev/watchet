package hostmetrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type taskRun struct {
	started  time.Time
	duration time.Duration
	result   string
}

type taskMetrics struct {
	mu           sync.Mutex
	current      time.Time
	last         taskRun
	rollupFailed bool
}

func (m *taskMetrics) begin(now time.Time, rollup bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !rollup && m.rollupFailed {
		m.rollupFailed = false
		return false
	}
	m.rollupFailed = false
	if m.current.IsZero() {
		m.current = now
	}
	return true
}

func (m *taskMetrics) finish(now time.Time, result string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.last = taskRun{m.current, now.Sub(m.current), result}
	m.current = time.Time{}
}

func (s *Service) timedRollup(ctx context.Context, tx *db.Tx, hour time.Time) error {
	s.task.begin(s.clock.Now(), true)
	err := s.rollup(ctx, tx, hour)
	if err != nil {
		result := "failed"
		if errors.Is(err, errMinutesPending) {
			result = "deferred"
		}
		s.task.finish(s.clock.Now(), result)
		// The maintenance runner can call Prune with an older watermark after a failed hour.
		s.task.mu.Lock()
		s.task.rollupFailed = true
		s.task.mu.Unlock()
	}
	return err
}

func (s *Service) timedPrune(ctx context.Context, now, mark time.Time) error {
	if !s.task.begin(s.clock.Now(), false) {
		return nil
	}
	err := s.prune(ctx, now, mark)
	result := "ok"
	if err != nil {
		result = "failed"
	}
	s.task.finish(s.clock.Now(), result)
	return err
}

// WriteMetrics emits the host metrics module's Prometheus samples.
func (s *Service) WriteMetrics(w io.Writer) {
	_, _ = fmt.Fprintf(w, "watchet_metrics_samples_total{result=\"stored\"} %d\n", s.stored.Load())
	_, _ = fmt.Fprintf(w, "watchet_metrics_samples_total{result=\"duplicate\"} %d\n", s.duplicate.Load())
	_, _ = fmt.Fprintf(w, "watchet_metrics_samples_total{result=\"skipped\"} %d\n", s.skipped.Load())
	_, _ = fmt.Fprintf(w, "watchet_metrics_busy_total{queue=\"live\"} %d\n", s.busyLive.Load())
	_, _ = fmt.Fprintf(w, "watchet_metrics_busy_total{queue=\"replay\"} %d\n", s.busyReplay.Load())

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	q := s.db.Reader()
	if state, err := readState(ctx, q); err == nil {
		_, _ = fmt.Fprintf(w, "watchet_metrics_rollup_lag_seconds %d\n", s.clock.Now().Unix()-state.minuteDone-60)
	}
	if counts, err := countServerStatuses(ctx, q); err == nil {
		for i, status := range []string{"pending", "online", "offline"} {
			_, _ = fmt.Fprintf(w, "watchet_servers{status=%q} %d\n", status, counts[i])
		}
	}
	s.task.mu.Lock()
	last := s.task.last
	s.task.mu.Unlock()
	var started int64
	if !last.started.IsZero() {
		started = last.started.UnixMilli()
	}
	_, _ = fmt.Fprintf(w, "watchet_metrics_task_started_ms %d\nwatchet_metrics_task_seconds %g\n", started, last.duration.Seconds())
	for _, result := range []string{"ok", "deferred", "failed"} {
		value := 0
		if result == last.result {
			value = 1
		}
		_, _ = fmt.Fprintf(w, "watchet_metrics_task_result{result=%q} %d\n", result, value)
	}
}
