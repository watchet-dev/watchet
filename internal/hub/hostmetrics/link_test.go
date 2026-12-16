package hostmetrics_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/metrics"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/proto"
)

type readings struct{ last atomic.Int64 }

func (s *readings) Read(_ context.Context, ts int64, _ bool, _ metrics.Filters) metrics.Sample {
	s.last.Store(ts)
	cpu := 25.5
	return metrics.Sample{TS: ts, CPU: &cpu}
}

func wait(t *testing.T, f func() bool) {
	t.Helper()
	// The cap only matters when the condition never comes; 3 s failed under a loaded Pi (verify, 2026-12-15).
	deadline := time.Now().Add(10 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatal("condition did not arrive")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestS3_VAL_1_S3_CFG_2_S3_MSG_4_S3_MNT_5_AgentIngest(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents())
	seed := h.Seed()
	base := "/api/watchet/w/" + seed.W.Slug + "/servers"
	create := seed.Dev.Do(http.MethodPost, base, map[string]string{"name": "Metrics fixture"})
	if create.Status() != 201 {
		t.Fatalf("create: %d %s", create.Status(), create.Code())
	}
	var issue struct {
		Code string `json:"enroll_code"`
	}
	create.Decode(&issue)
	enroll := h.Anon().Do(http.MethodPost, "/api/watchet/agent/enroll", map[string]string{"code": issue.Code, "hostname": "metrics"})
	if enroll.Status() != 200 {
		t.Fatalf("enroll: %d %s", enroll.Status(), enroll.Code())
	}
	var agent struct {
		ID    string `json:"server_id"`
		Token string `json:"token"`
	}
	enroll.Decode(&agent)
	id, token := agent.ID, agent.Token
	path := "/api/watchet/w/" + seed.W.Slug + "/servers/" + id
	source := &readings{}
	var sender module.Sender
	a := h.Agent(t, "metrics", token,
		apptest.AgentModule(metrics.NewModule(metrics.Options{Clock: h.Clock(), Source: source})),
		apptest.AgentModule(module.Module{Name: "fixture", Start: func(_ context.Context, s module.Sender) error { sender = s; return nil }}),
	)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := a.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	configFrames := func() int {
		var n int
		for _, frame := range a.Received() {
			if frame.Type == "config" {
				n++
			}
		}
		return n
	}
	bad := seed.Dev.Do(http.MethodPatch, path, map[string]any{"docker_enabled": "yes", "sample_interval_s": 4})
	if bad.Status() != 400 || bad.Code() != "validation" {
		t.Fatalf("invalid PATCH: %d %s", bad.Status(), bad.Code())
	}
	var problem struct {
		Fields map[string]json.RawMessage
	}
	bad.Decode(&problem)
	if len(problem.Fields) != 2 || configFrames() != 0 {
		t.Fatalf("invalid PATCH details: %+v, frames %d", problem, configFrames())
	}
	good := seed.Dev.Do(http.MethodPatch, path, map[string]any{"sample_interval_s": 5, "send_interval_s": 10})
	if good.Status() != 200 {
		t.Fatalf("config PATCH: %d %s", good.Status(), good.Code())
	}
	wait(t, func() bool {
		return configFrames() == 1 &&
			slices.ContainsFunc(a.Sent(), func(e proto.Envelope) bool { return e.Type == "ack" })
	})
	wait(t, func() bool { return h.Clock().WaitersIn(time.Second) > 0 })
	h.Clock().Advance(time.Second)
	var sent proto.Envelope
	wait(t, func() bool {
		for _, e := range a.Sent() {
			if e.Type == "metrics" {
				sent = e
				return true
			}
		}
		return false
	})
	sampled := h.Clock().Now().Unix()
	// A DB write queued meanwhile also waits on a 5 s fake timer, so waiting for any
	// 5 s timer could move the clock before the hub queues the row: step until the ack.
	acked := func() bool {
		return slices.ContainsFunc(a.Received(), func(e proto.Envelope) bool { return e.Type == "ack" && e.Re != nil && *e.Re == sent.ID })
	}
	deadline := time.Now().Add(60 * time.Second)
	for !acked() {
		if time.Now().After(deadline) {
			t.Fatal("no ack for the first metrics envelope")
		}
		h.Clock().Advance(time.Second)
		time.Sleep(200 * time.Millisecond)
	}
	if got := source.last.Load(); got < sampled {
		t.Fatalf("no sample after config change: %d", got)
	}
	err := sender.Request(ctx, "metrics", json.RawMessage(`{"replay":false,"samples":[{"ts":1,"uptime_s":1.5}]}`))
	var badMessage *module.HubError
	if !errors.As(err, &badMessage) || badMessage.Code != proto.CodeBadMessage {
		t.Fatalf("bad wire message: %v", err)
	}
}
