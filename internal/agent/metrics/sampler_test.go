package metrics

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/proto"
)

type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logBuffer) count(text string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.buf.String(), text)
}

func expectLive(t *testing.T, call requestCall, want ...int64) {
	t.Helper()
	replay, samples := decodeRequest(t, call)
	got := make([]int64, 0, len(samples))
	for _, s := range samples {
		got = append(got, s.TS)
	}
	if replay || len(got) != len(want) {
		t.Fatal(replay, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatal(got)
		}
	}
}

func TestS3_AGM_2_ClockStepBackResumesSampling(t *testing.T) {
	logs := &logBuffer{}
	_, c, f, ticks := startAgentModuleLog(t, 1, cfgJSON, slog.New(slog.NewTextHandler(logs, nil)))
	tick(t, c, ticks, 122, true)
	c.reply(t, receive(t, f.calls), nil)
	tick(t, c, ticks, 125, false)

	c.step.Store(int64(-100 * time.Second))
	before := c.rearms.Load()
	c.Set(time.Unix(130, 0)) // the timer armed for 130 fires at the new wall clock 30
	until(t, func() bool { return c.rearms.Load() > before })
	if len(ticks) != 0 || len(f.calls) != 0 {
		t.Fatal("nothing is due at the step")
	}
	if n := logs.count("clock stepped back"); n != 1 {
		t.Fatalf("%d warnings", n)
	}

	tick(t, c, ticks, 35, true)
	tick(t, c, ticks, 40, true)
	// 125 was stamped by the clock before the step; the hub refuses a message whose samples are not ascending.
	expectLive(t, receive(t, f.calls), 35, 40)
	if n := logs.count("clock stepped back"); n != 1 {
		t.Fatalf("%d warnings", n)
	}
}

func TestS3_AGM_2_StepBackDiscardsBuiltMessage(t *testing.T) {
	_, c, f, ticks := startAgentModule(t, 1, cfgJSON)
	tick(t, c, ticks, 122, true)
	// The hub fails the live message; it waits to be retried on the clock from before the step.
	c.reply(t, receive(t, f.calls), &module.HubError{Code: proto.CodeInternal})
	tick(t, c, ticks, 125, false)

	c.step.Store(int64(-100 * time.Second))
	before := c.rearms.Load()
	c.Set(time.Unix(130, 0))
	until(t, func() bool { return c.rearms.Load() > before })

	tick(t, c, ticks, 35, true)
	tick(t, c, ticks, 40, true)
	// The built message held 122 and its retry time from before the step: neither may hold back the new samples.
	expectLive(t, receive(t, f.calls), 35, 40)
}

func TestS3_AGM_2_ClockStepForwardSkipsWithoutCatchUp(t *testing.T) {
	_, c, f, ticks := startAgentModule(t, 1, cfgJSON)
	tick(t, c, ticks, 122, true)
	c.reply(t, receive(t, f.calls), nil)
	tick(t, c, ticks, 125, false)

	c.step.Store(int64(100 * time.Second))
	before := c.rearms.Load()
	c.Set(time.Unix(130, 0)) // the timer armed for 130 fires at the new wall clock 230
	live := receive(t, f.calls)
	until(t, func() bool { return c.rearms.Load() > before })
	if len(ticks) != 0 {
		t.Fatal("a tick more than one interval late is skipped")
	}
	expectLive(t, live, 125)
	c.reply(t, live, nil)

	tick(t, c, ticks, 235, true)
	tick(t, c, ticks, 240, true)
	expectLive(t, receive(t, f.calls), 235, 240)
}
