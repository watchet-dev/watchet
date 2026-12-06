// Package hostmetricstest provides real-wire agents and Docker fixtures for Stage 3 tests.
package hostmetricstest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/metrics"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/proto"
)

type Sample struct {
	metrics.Sample
	Docker     *docker.Observation `json:"docker,omitempty"`
	Containers []docker.Container  `json:"containers,omitempty"`
}

func Generate(ts int64, mounts, containers int) Sample {
	cpu := 22.0
	sample := Sample{Sample: metrics.Sample{
		TS: ts, CPU: &cpu, Load: &[3]float64{0.5, 0.3, 0.2},
		Mem: &metrics.Memory{Used: 512 << 20, Total: 4 << 30, Cached: 100 << 20},
	}}
	if mounts > 0 {
		disks := make([]metrics.Disk, mounts)
		for i := range disks {
			name := "/"
			if i > 0 {
				name = fmt.Sprintf("/data%d", i)
			}
			disks[i] = metrics.Disk{Mount: name, Used: 1 << 30, Total: 4 << 30, Avail: 3 << 30}
		}
		sample.Disks = &disks
	}
	if containers > 0 {
		sample.Docker = &docker.Observation{State: "ok"}
		sample.Containers = make([]docker.Container, containers)
		for i := range sample.Containers {
			used, limit := uint64(5<<20), uint64(80<<20)
			sample.Containers[i] = docker.Container{
				Name: fmt.Sprintf("container-%03d", i), Image: "fixture.local/test",
				State: "running", CPU: &cpu, MemUsed: &used, MemLimit: &limit,
			}
		}
	}
	return sample
}

type Reply struct {
	ID      string
	At      time.Time
	Newest  int64
	Latency time.Duration
	Replay  bool
	Code    string
}

type request struct {
	sent    time.Time
	replay  bool
	samples []Sample
}

type FakeAgent struct {
	Name, ServerID string
	wire           *gatewaytest.Agent
	clock          clock.Clock
	version        int
	stop           context.CancelFunc
	done           chan struct{}
	mu             sync.Mutex
	inflight       map[string]request
	reply          []Reply
	closeErr       error
	barriers       map[string]chan struct{}
	drop           bool
}

func Wrap(t *testing.T, wire *gatewaytest.Agent, c clock.Clock, name, id string) *FakeAgent {
	t.Helper()
	a := &FakeAgent{Name: name, ServerID: id, wire: wire, clock: c, inflight: make(map[string]request), barriers: make(map[string]chan struct{})}
	t.Cleanup(a.Cut)
	return a
}

func (a *FakeAgent) Connect(ctx context.Context) error {
	if a.done != nil {
		return errors.New("fake agent is already connected")
	}
	handshake, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := a.wire.Connect(handshake); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{
		"agent_version": "1.2.3", "protocol": map[string]int{"min": 1, "max": 2},
		"host": map[string]any{"hostname": a.Name, "cores": 8}, "capabilities": []string{"metrics"},
	})
	if err == nil {
		err = a.wire.Send(handshake, proto.Envelope{V: 1, Type: "hello", ID: db.NewID(a.clock), TS: a.clock.Now().Unix(), Data: body})
	}
	var welcome proto.Envelope
	if err == nil {
		welcome, err = a.wire.Receive(handshake)
	}
	if err != nil || welcome.Type != "welcome" {
		a.wire.Disconnect()
		return fmt.Errorf("fake agent welcome: %s: %w", welcome.Type, errors.Join(err, errors.New("expected welcome")))
	}
	a.version = welcome.V
	session, stop := context.WithCancel(ctx)
	a.stop, a.done = stop, make(chan struct{})
	go a.receive(session, a.done)
	return nil
}

func (a *FakeAgent) Cut() {
	if a.done != nil {
		a.stop()
		a.wire.Disconnect()
		<-a.done
		a.done = nil
	}
}

func (a *FakeAgent) Closed() <-chan struct{} { return a.done }

func (a *FakeAgent) DropFrames(drop bool) { a.drop = drop }

func (a *FakeAgent) CloseError() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closeErr
}

func (a *FakeAgent) Send(ctx context.Context, replay bool, samples []Sample) (string, error) {
	id := db.NewID(a.clock)
	if a.drop {
		return id, nil
	}
	payload := struct {
		Replay  bool     `json:"replay"`
		Samples []Sample `json:"samples"`
	}{replay, samples}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	now := a.clock.Now()
	a.mu.Lock()
	a.inflight[id] = request{sent: now, replay: replay, samples: slices.Clone(samples)}
	a.mu.Unlock()
	err = a.wire.Send(ctx, proto.Envelope{V: a.version, Type: "metrics", ID: id, TS: now.Unix(), Data: body})
	return id, err
}

// Sync proves the gateway read valid frames sent before its immediate error.
func (a *FakeAgent) Sync(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	id, received := db.NewID(a.clock), make(chan struct{})
	a.mu.Lock()
	a.barriers[id] = received
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.barriers, id)
		a.mu.Unlock()
	}()
	msg := proto.Envelope{V: a.version, Type: "metrics", ID: id, TS: a.clock.Now().Unix(), Data: json.RawMessage(`{"replay":false,"samples":[]}`)}
	if err := a.wire.Send(ctx, msg); err != nil {
		return err
	}
	select {
	case <-received:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-a.done:
		return a.CloseError()
	}
}

func (a *FakeAgent) receive(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	for {
		env, err := a.wire.Receive(ctx)
		if err != nil {
			a.mu.Lock()
			a.closeErr = err
			a.mu.Unlock()
			return
		}
		if env.Re == nil || env.Type != "ack" && env.Type != "error" {
			continue
		}
		var failure proto.Error
		_ = json.Unmarshal(env.Data, &failure)
		now := a.clock.Now()
		a.mu.Lock()
		if received := a.barriers[*env.Re]; received != nil {
			delete(a.barriers, *env.Re)
			close(received)
		}
		msg, ok := a.inflight[*env.Re]
		if ok && len(msg.samples) > 0 {
			newest := msg.samples[len(msg.samples)-1].TS
			a.reply = append(a.reply, Reply{*env.Re, now, newest, now.Sub(msg.sent), msg.replay, failure.Code})
			if env.Type == "ack" {
				delete(a.inflight, *env.Re)
			}
		}
		a.mu.Unlock()
	}
}

func (a *FakeAgent) Replies() []Reply {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Reply(nil), a.reply...)
}

func (a *FakeAgent) Unacked() []Sample {
	a.mu.Lock()
	defer a.mu.Unlock()
	var samples []Sample
	for _, msg := range a.inflight {
		samples = append(samples, msg.samples...)
	}
	clear(a.inflight)
	return ReplaySamples(samples)
}

func ReplaySamples(samples []Sample) []Sample {
	slices.SortFunc(samples, func(a, b Sample) int { return cmp.Compare(a.TS, b.TS) })
	for i := range samples {
		samples[i].Docker, samples[i].Containers = nil, nil
	}
	return slices.CompactFunc(samples, func(a, b Sample) bool { return a.TS == b.TS })
}
