package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

type reading struct {
	ts      int64
	disk    bool
	filters Filters
}

type agentSource struct{ ticks chan reading }

func (s agentSource) Read(_ context.Context, ts int64, disk bool, filters Filters) Sample {
	s.ticks <- reading{ts: ts, disk: disk, filters: filters}
	return Sample{TS: ts}
}

type dockerSource struct{ count int }

func (s *dockerSource) Read(context.Context, int) (docker.Observation, []docker.Container) {
	s.count++
	return docker.Observation{State: "ok"}, []docker.Container{{Name: strings.Repeat("a", s.count), State: "running"}}
}

type requestCall struct {
	data   json.RawMessage
	answer chan error
	done   <-chan struct{}
}

type samplerClock struct {
	*clock.Fake
	first  atomic.Bool
	rearms atomic.Uint64
	// step shifts the wall clock the sampler reads without moving its timers, like an NTP step.
	step atomic.Int64
}

func (c *samplerClock) Now() time.Time { return c.Fake.Now().Add(time.Duration(c.step.Load())) }

type watchedTimer struct {
	clock.Timer
	rearms *atomic.Uint64
}

func (t watchedTimer) Reset(d time.Duration) bool {
	active := t.Timer.Reset(d)
	t.rearms.Add(1)
	return active
}

func (c *samplerClock) NewTimer(d time.Duration) clock.Timer {
	timer := c.Fake.NewTimer(d)
	if c.first.CompareAndSwap(false, true) {
		return watchedTimer{timer, &c.rearms}
	}
	return timer
}

func (c *samplerClock) reply(t *testing.T, call requestCall, err error) {
	t.Helper()
	before := c.rearms.Load()
	call.answer <- err
	until(t, func() bool { return c.rearms.Load() > before })
}

type senderFake struct {
	seq   atomic.Uint64
	calls chan requestCall
	// hold, when set, keeps a timed-out request from returning until the test receives from it, so the test can
	// wait for the sampler to handle the timeout before it moves the clock again.
	hold chan struct{}
}

func (*senderFake) Live(string, any) error    { panic("metrics should use Request") }
func (*senderFake) Durable(string, any) error { panic("metrics should use Request") }

func (f *senderFake) WaitOnline(ctx context.Context) (uint64, error) {
	if seq := f.seq.Load(); seq != 0 {
		return seq, nil
	}
	<-ctx.Done()
	return 0, ctx.Err()
}

func (f *senderFake) Request(ctx context.Context, typ string, data any) error {
	if typ != "metrics" {
		panic("wrong request type")
	}
	if module.SessionFromContext(ctx) != f.seq.Load() {
		return module.ErrOffline
	}
	call := requestCall{data: data.(json.RawMessage), answer: make(chan error, 1), done: ctx.Done()}
	f.calls <- call
	select {
	case err := <-call.answer:
		return err
	case <-ctx.Done():
		if f.hold != nil && errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			f.hold <- struct{}{}
		}
		return ctx.Err()
	}
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
		var zero T
		return zero
	}
}

func until(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !ok() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !ok() {
		t.Fatal("timed out waiting for state")
	}
}

const cfgJSON = `{"sample_interval_s":5,"send_interval_s":10,"disk_interval_s":10,"docker":true,"mounts_exclude":["/local"],"nic_exclude":["lo"]}`

func startAgentModule(t *testing.T, seq uint64, raw string) (module.Module, *samplerClock, *senderFake, chan reading) {
	t.Helper()
	return startAgentModuleLog(t, seq, raw, slog.Default())
}

func startAgentModuleLog(t *testing.T, seq uint64, raw string, log *slog.Logger) (module.Module, *samplerClock, *senderFake, chan reading) {
	t.Helper()
	c := &samplerClock{Fake: clock.NewFake(time.Unix(121, 0))}
	ticks := make(chan reading, 10)
	f := &senderFake{calls: make(chan requestCall, 10)}
	f.seq.Store(seq)
	m := NewModule(Options{
		Clock: c, Log: log, Buffer: time.Hour, Cores: 8, Source: agentSource{ticks}, Docker: &dockerSource{},
		Load: func() ([]byte, error) { return []byte(raw), nil },
	})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	if m.Name != "metrics" {
		t.Fatalf("module name %s", m.Name)
	}
	if err := m.Start(ctx, f); err != nil {
		t.Fatal(err)
	}
	if got := receive(t, ticks); got.ts != 121 || got.disk {
		t.Fatal(got)
	}
	until(t, func() bool { return c.WaitersIn(time.Second) == 1 })
	return m, c, f, ticks
}

// tick moves the clock to the wall-clock second ts and expects the sample of that second.
func tick(t *testing.T, c *samplerClock, ticks <-chan reading, ts int64, disk bool) reading {
	t.Helper()
	before := c.rearms.Load()
	c.Set(time.Unix(ts, 0).Add(-time.Duration(c.step.Load())))
	got := receive(t, ticks)
	if got.ts != ts || got.disk != disk {
		t.Fatalf("tick %d disk %t: %+v", ts, disk, got)
	}
	until(t, func() bool { return c.rearms.Load() > before })
	return got
}

func decodeRequest(t *testing.T, call requestCall) (bool, []wireSample) {
	t.Helper()
	var msg struct {
		Replay  bool
		Samples []wireSample
	}
	if err := json.Unmarshal(call.data, &msg); err != nil {
		t.Fatal(err)
	}
	return msg.Replay, msg.Samples
}

func TestS3_AGM_1_S3_AGM_2_S3_AGM_8_PersistedConfigAndSampler(t *testing.T) {
	m, c, _, ticks := startAgentModule(t, 0, cfgJSON)
	if got := tick(t, c, ticks, 122, true); got.filters.Mounts[0] != "/local" {
		t.Fatal(got)
	}
	if err := m.ApplyConfig(json.RawMessage(strings.Replace(cfgJSON, `"send_interval_s":10`, `"send_interval_s":9`, 1))); err == nil {
		t.Fatal("invalid interval accepted")
	}
	tick(t, c, ticks, 125, false)
	tick(t, c, ticks, 130, true)
	until(t, func() bool { return c.WaitersIn(5*time.Second) > 0 })
	c.Set(time.Unix(151, 0))
	until(t, func() bool { return c.WaitersIn(4*time.Second) > 0 })
	tick(t, c, ticks, 155, true)
}

func TestS3_AGM_1_ApplyPersistsOnlyValidConfig(t *testing.T) {
	var writes int
	var persisted []byte
	m := NewModule(Options{Save: func(raw []byte) error { writes++; persisted = bytes.Clone(raw); return nil }})
	if err := m.ApplyConfig(json.RawMessage(cfgJSON)); err != nil || writes != 1 {
		t.Fatal(writes, err)
	}
	for _, patch := range []string{
		`"docker":null`, `"mounts_exclude":["relative"]`, `"nic_exclude":["a[b]"]`, `"nic_exclude":["eth*","eth*"]`,
		`"sample_interval_s":61`, `"disk_interval_s":3601`,
	} {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(cfgJSON), &obj); err != nil {
			t.Fatal(err)
		}
		var replacement map[string]json.RawMessage
		if err := json.Unmarshal([]byte("{"+patch+"}"), &replacement); err != nil {
			t.Fatal(err)
		}
		for k, v := range replacement {
			obj[k] = v
		}
		raw, err := json.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.ApplyConfig(raw); err == nil {
			t.Errorf("invalid configuration accepted: %s", raw)
		}
	}
	var after Config
	if writes != 1 || json.Unmarshal(persisted, &after) != nil || after.SampleInterval != 5 {
		t.Fatal(writes, string(persisted))
	}
}

func TestS3_AGM_3_Ring(t *testing.T) {
	var q ring
	q.resize(bufferCapacity(10*time.Minute, 60))
	for i := int64(1); i <= 11; i++ {
		full := q.push(queuedSample{sample: Sample{TS: i}})
		if full != (i == 11) {
			t.Fatal(i, full)
		}
	}
	if q.at(0).sample.TS != 2 || q.size != 10 {
		t.Fatal(q)
	}
	q.resize(3)
	if q.size != 3 || q.at(0).sample.TS != 9 || q.at(2).sample.TS != 11 {
		t.Fatal(q)
	}
	if bufferCapacity(6*time.Hour, 5) != 4320 || bufferCapacity(time.Hour+time.Second, 5) != 721 {
		t.Fatal("wrong ceiling")
	}
}

func TestS3_AGM_4_S3_AGM_5_S3_AGM_6_ReconnectAndConcurrentReplay(t *testing.T) {
	_, c, f, ticks := startAgentModule(t, 0, cfgJSON)
	tick(t, c, ticks, 122, true)
	tick(t, c, ticks, 125, false)
	f.seq.Store(1)
	tick(t, c, ticks, 130, true)
	first := receive(t, f.calls)
	if replay, s := decodeRequest(t, first); replay || len(s) != 1 || s[0].TS != 130 || (*s[0].Containers)[0].Name != "aaa" {
		t.Fatal(replay, s)
	}
	f.seq.Store(2)
	c.reply(t, first, module.ErrOffline)
	tick(t, c, ticks, 135, false)
	live := receive(t, f.calls)
	if replay, s := decodeRequest(t, live); replay || len(s) != 1 || s[0].TS != 135 {
		t.Fatal(replay, s)
	}
	c.reply(t, live, nil)
	backlog := receive(t, f.calls)
	if replay, s := decodeRequest(t, backlog); !replay || len(s) != 3 || s[0].TS != 122 || s[2].TS != 130 || s[2].Docker != nil || s[2].Containers != nil {
		t.Fatal(replay, s)
	}
	tick(t, c, ticks, 140, true)
	next := receive(t, f.calls)
	if replay, s := decodeRequest(t, next); replay || s[0].TS != 140 {
		t.Fatal(replay, s)
	}
	c.reply(t, next, nil)
	c.reply(t, backlog, &module.HubError{Code: proto.CodeBusy})
	tick(t, c, ticks, 145, false)
	tick(t, c, ticks, 150, true)
	for range 2 {
		req := receive(t, f.calls)
		if replay, _ := decodeRequest(t, req); replay && !bytes.Equal(req.data, backlog.data) {
			t.Fatal("replay payload changed")
		}
		c.reply(t, req, nil)
	}
}

func TestS3_AGM_5_LiveRetryRules(t *testing.T) {
	_, c, f, ticks := startAgentModule(t, 1, cfgJSON)
	f.hold = make(chan struct{})
	tick(t, c, ticks, 122, true)
	start := receive(t, f.calls)
	c.reply(t, start, &module.HubError{Code: proto.CodeBusy})
	tick(t, c, ticks, 125, false)
	before := c.rearms.Load()
	c.Set(time.Unix(127, 0))
	busy := receive(t, f.calls)
	until(t, func() bool { return c.rearms.Load() > before })
	if !bytes.Equal(start.data, busy.data) {
		t.Fatal("busy payload changed")
	}
	c.reply(t, busy, &module.HubError{Code: proto.CodeInternal})
	tick(t, c, ticks, 130, true)
	internal := receive(t, f.calls)
	if !bytes.Equal(start.data, internal.data) {
		t.Fatal("internal payload changed")
	}
	tick(t, c, ticks, 135, false)
	tick(t, c, ticks, 140, true)
	tick(t, c, ticks, 145, false)
	tick(t, c, ticks, 150, true)
	tick(t, c, ticks, 155, false)
	tick(t, c, ticks, 160, true)
	receive(t, internal.done)
	before = c.rearms.Load()
	receive(t, f.hold)
	until(t, func() bool { return c.rearms.Load() > before })
	tick(t, c, ticks, 165, false)
	tick(t, c, ticks, 170, true)
	timeout := receive(t, f.calls)
	if !bytes.Equal(start.data, timeout.data) {
		t.Fatal("timeout payload changed")
	}
	c.reply(t, timeout, &module.HubError{Code: proto.CodeBadMessage})
	tick(t, c, ticks, 175, false)
	tick(t, c, ticks, 180, true)
	next := receive(t, f.calls)
	if replay, s := decodeRequest(t, next); replay || s[0].TS != 125 || s[len(s)-1].TS != 180 || s[0].Docker != nil || s[len(s)-1].Docker == nil {
		t.Fatal(replay, s)
	}
	c.reply(t, next, nil)
}

func TestS3_AGM_7_ChunkLimits(t *testing.T) {
	c := clock.NewFake(time.Unix(100, 0))
	s := newSampler(Options{Clock: c, Log: slog.Default(), Buffer: time.Hour}, DefaultConfig(), nil)
	for i := int64(1); i <= 101; i++ {
		s.ring.push(queuedSample{sample: Sample{TS: i}})
	}
	msg := s.build(true)
	if replay, samples := decodeRequest(t, requestCall{data: msg.data}); !replay || len(samples) != 100 || samples[99].TS != 100 {
		t.Fatal(replay, len(samples))
	}
	s.ring.resize(0)
	s.ring.resize(10)
	big := []Disk{{Mount: strings.Repeat("a", 128<<10)}}
	tooBig := []Disk{{Mount: strings.Repeat("a", 256<<10)}}
	s.ring.push(queuedSample{sample: Sample{TS: 1, Disks: &tooBig}})
	s.ring.push(queuedSample{sample: Sample{TS: 2, Disks: &big}})
	s.ring.push(queuedSample{sample: Sample{TS: 3, Disks: &big}})
	msg = s.build(true)
	replay, samples := decodeRequest(t, requestCall{data: msg.data})
	envelope, err := proto.Encode(proto.Envelope{V: 1, Type: "metrics", ID: "00000000000000000000000000", TS: 100, Data: msg.data})
	if err != nil || !replay || len(samples) != 1 || samples[0].TS != 2 || len(envelope) > 256<<10 || s.ring.size != 2 {
		t.Fatal(err, replay, len(samples), len(envelope), s.ring.size)
	}
}

func TestS3_AGM_5_S3_AGM_7_LiveSizeLimitKeepsNewest(t *testing.T) {
	c := clock.NewFake(time.Unix(100, 0))
	s := newSampler(Options{Clock: c, Log: slog.Default(), Buffer: time.Hour}, DefaultConfig(), nil)
	s.seq = 1
	big := []Disk{{Mount: strings.Repeat("a", 100<<10)}}
	for ts := int64(1); ts <= 3; ts++ {
		s.ring.push(queuedSample{sample: Sample{TS: ts, Disks: &big}, seq: 1})
	}
	s.observation = wireSample{Sample: Sample{TS: 3, Disks: &big}, Docker: &docker.Observation{State: "ok"}}
	replay, samples := decodeRequest(t, requestCall{data: s.build(false).data})
	if replay || len(samples) != 2 || samples[0].TS != 2 || samples[1].TS != 3 || samples[1].Docker == nil {
		t.Fatal(replay, len(samples))
	}
	if s.ring.at(0).seq != 0 || s.ring.at(1).seq != 1 || s.ring.size != 3 {
		t.Fatal("the oldest sample should become backlog")
	}
}

func TestS3_AGM_4_AckAfterSessionEndRetiresSamples(t *testing.T) {
	_, c, f, ticks := startAgentModule(t, 0, cfgJSON)
	tick(t, c, ticks, 122, true)
	tick(t, c, ticks, 125, false)
	f.seq.Store(1)
	tick(t, c, ticks, 130, true)
	first := receive(t, f.calls)
	f.seq.Store(2)
	c.reply(t, first, nil)
	tick(t, c, ticks, 135, false)
	live := receive(t, f.calls)
	if replay, s := decodeRequest(t, live); replay || len(s) != 1 || s[0].TS != 135 {
		t.Fatal(replay, s)
	}
	c.reply(t, live, nil)
	backlog := receive(t, f.calls)
	if replay, s := decodeRequest(t, backlog); !replay || len(s) != 2 || s[0].TS != 122 || s[1].TS != 125 {
		t.Fatal(replay, s)
	}
	c.reply(t, backlog, nil)
}
