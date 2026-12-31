package hostmetrics_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/metrics"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/test/hostmetricstest"
)

type captureApp struct{ app *app.App }

func (*captureApp) Name() string                                 { return "stage3_scenarios" }
func (m *captureApp) Register(a *app.App, _ *httpx.Router) error { m.app = a; return nil }
func (*captureApp) Start(context.Context) error                  { return nil }
func (*captureApp) Stop(context.Context) error                   { return nil }

type scenario struct {
	t    *testing.T
	h    *apptest.Hub
	f    apptest.Seed
	base string
	hook *captureApp
}

func newScenario(t *testing.T) scenario {
	t.Helper()
	hook := new(captureApp)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithTelegram(), apptest.WithFakeNet(true), apptest.WithModules(hook))
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(h.Logs())
		}
	})
	f := h.Seed()
	base := "/api/watchet/w/" + f.W.Slug
	wantHTTP(t, f.Adm.Do(http.MethodPatch, "/api/watchet/settings", map[string]string{"netcheck_targets": "127.0.0.1:12345"},
		apptest.Confirm("settings.netcheck", "global")), 200)
	wantHTTP(t, f.Dev.Do(http.MethodPost, base+"/channels", map[string]any{
		"name": "Ops", "type": "telegram", "config": map[string]any{"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZscenario", "chat_id": -1001},
	}), 201)
	h.Clock().Advance(3 * time.Minute)
	return scenario{t, h, f, base, hook}
}

func wantHTTP(t *testing.T, r *apptest.Response, status int) {
	t.Helper()
	if r.Status() != status {
		t.Fatalf("HTTP %d, want %d: %s", r.Status(), status, r.Body())
	}
}

func (s scenario) provision(name string) (id, token string) {
	s.t.Helper()
	r := s.f.Dev.Do(http.MethodPost, s.base+"/servers", map[string]string{"name": name})
	wantHTTP(s.t, r, 201)
	var issue struct {
		Code string `json:"enroll_code"`
	}
	r.Decode(&issue)
	return s.enroll(issue.Code, name)
}

func (s scenario) enroll(code, name string) (id, token string) {
	s.t.Helper()
	r := s.h.Anon().Do(http.MethodPost, "/api/watchet/agent/enroll", map[string]string{"code": code, "hostname": name})
	wantHTTP(s.t, r, 200)
	var reply struct {
		ID    string `json:"server_id"`
		Token string
	}
	r.Decode(&reply)
	return reply.ID, reply.Token
}

func (s scenario) fake(name string) *hostmetricstest.FakeAgent {
	s.t.Helper()
	id, token := s.provision(name)
	// The fake agents send 5-second samples; the hub drops closer ones by the server's interval (S3-ING-8).
	wantHTTP(s.t, s.f.Dev.Do(http.MethodPatch, s.base+"/servers/"+id, map[string]int{"sample_interval_s": 5}), 200)
	a := hostmetricstest.Wrap(s.t, s.h.WireAgent(s.t, token), s.h.Clock(), name, id)
	if err := a.Connect(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
	return a
}

func (s scenario) step(duration time.Duration) {
	s.t.Helper()
	for duration > 0 {
		step := min(duration, time.Second)
		s.h.Clock().Advance(step)
		duration -= step
		// The hub's timeouts run on the fake clock: a link whose pong misses a 10 s timer is closed, a send gets 15 s.
		// Under load they expired before the hub did the work, so each fake second waits for the queued writes and
		// leaves the agents real time to answer pings (S3-A5, 2026-12-22).
		if err := s.hook.app.DB.WriteLow(s.t.Context(), func(*db.Tx) error { return nil }); err != nil {
			s.t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s scenario) until(limit time.Duration, f func() bool) {
	s.t.Helper()
	for elapsed := time.Duration(0); !f(); elapsed += time.Second {
		if elapsed >= limit {
			s.t.Fatalf("condition missing after %s of fake time", elapsed)
		}
		s.step(time.Second)
	}
}

func (s scenario) status(id string) string {
	s.t.Helper()
	return s.h.Read(s.t, `SELECT status FROM servers WHERE id=?`, id)[0]["status"].(string)
}

func (s scenario) incidents(id, state string) int {
	s.t.Helper()
	rows := s.h.Read(s.t, `SELECT count(*) AS n FROM incidents WHERE source_type='server' AND kind='server_offline'
 AND (source_id=? OR ?='') AND (state=? OR ?='')`, id, id, state, state)
	return int(rows[0]["n"].(int64))
}

func sendSamples(t *testing.T, a *hostmetricstest.FakeAgent, replay bool, samples ...hostmetricstest.Sample) string {
	t.Helper()
	id, err := a.Send(t.Context(), replay, samples)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	return id
}

func hasAck(a *hostmetricstest.FakeAgent, id string) bool {
	return slices.ContainsFunc(a.Replies(), func(r hostmetricstest.Reply) bool { return r.ID == id && r.Code == "" })
}

func (s scenario) awaitAck(a *hostmetricstest.FakeAgent, id string) {
	s.t.Helper()
	s.settle(func() bool { return hasAck(a, id) })
}

// settle steps the batchers' 5 s flush interval and waits for ready on a stopped clock. A batch that reached the hub
// after the last step waits for a flush timer the stopped clock never fires, so after 10 s the clock follows real
// time. Not sooner and not faster: a clock running ahead under -race fired the hub's jobs and deadlines faster than
// the writes kept up, and the replay scenario never caught up (2026-12-17).
func (s scenario) settle(ready func() bool) {
	s.t.Helper()
	s.step(5 * time.Second)
	start := time.Now()
	for !ready() {
		waited := time.Since(start)
		if waited > 40*time.Second {
			s.t.Fatal("condition did not arrive")
		}
		if waited > 10*time.Second {
			s.h.Clock().Advance(10 * time.Millisecond)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestS3_A2_S3_5_OfflineAndReplay(t *testing.T) {
	s := newScenario(t)
	id, token := s.provision("offline")
	root := os.DirFS("../../agent/metrics/testdata/pi5/1")
	reader := metrics.NewCollector(root, s.h.Clock(), nil, fixedDisk{})
	agent := s.h.Agent(t, id, token, apptest.AgentModule(metrics.NewModule(metrics.Options{Clock: s.h.Clock(), Source: reader})))
	if err := agent.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.until(time.Minute, func() bool { return s.status(id) == "online" })
	agent.Disconnect()
	// Give the offline sampler a complete three-minute interval on its 10-second grid.
	from := s.h.Clock().Now().Add(10 * time.Second).Truncate(10 * time.Second)
	s.step(100 * time.Second)
	wait(t, func() bool { return s.status(id) == "offline" && s.incidents(id, "open") == 1 })
	// A minute leaves room for a send retried after its timeout (see apptest Delivered).
	s.until(time.Minute, func() bool { return s.h.Delivered(t) == 1 })
	to := from.Add(3 * time.Minute)
	s.step(to.Sub(s.h.Clock().Now()))
	if err := agent.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.until(60*time.Second, func() bool {
		return s.status(id) == "online" && s.incidents(id, "resolved") == 1 && s.h.Delivered(t) == 2 &&
			len(s.h.Read(t, "SELECT ts FROM metrics_raw WHERE server_id=? AND ts>=? AND ts<?", id, from.Unix(), to.Unix())) == 18
	})
	path := fmt.Sprintf("%s/servers/%s/metrics?res=raw&fields=cpu&from=%d&to=%d", s.base, id, from.UnixMilli(), to.UnixMilli())
	r := s.f.Obs.Do(http.MethodGet, path, nil)
	wantHTTP(t, r, 200)
	var series struct {
		Timestamps []int64 `json:"ts_ms"`
	}
	r.Decode(&series)
	if len(series.Timestamps) != 18 {
		t.Fatalf("raw replay point count: %d", len(series.Timestamps))
	}
	for i, ts := range series.Timestamps {
		if ts != from.Add(time.Duration(i)*10*time.Second).UnixMilli() {
			t.Fatal(series.Timestamps)
		}
	}
	s.step(3 * time.Minute)
	toMinute := to.Truncate(time.Minute)
	wait(t, func() bool {
		return s.h.Read(t, "SELECT minute_done FROM metrics_state")[0]["minute_done"].(int64) >= toMinute.Unix()-60 &&
			len(s.h.Read(t, "SELECT server_id FROM rollup_dirty WHERE server_id=?", id)) == 0
	})
	requireMatchingMinutes(t, s.h, id, from.Truncate(time.Minute), toMinute)
}

type fixedDisk struct{}

func (fixedDisk) StatFS(string) (metrics.DiskStats, error) {
	return metrics.DiskStats{Blocks: 100, Free: 70, Available: 70, Fragment: 4096}, nil
}

func requireMatchingMinutes(t *testing.T, h *apptest.Hub, id string, from, to time.Time) {
	t.Helper()
	got := h.Read(t, "SELECT ts,n,mem_used FROM metrics_1m WHERE server_id=? AND ts>=? AND ts<? ORDER BY ts", id, from.Unix(), to.Unix())
	want := h.Read(t, `SELECT ts-ts%60 AS ts,count(*) AS n,cast(round(avg(mem_used)) AS INTEGER) AS mem_used FROM metrics_raw
 WHERE server_id=? AND ts>=? AND ts<? GROUP BY ts/60 ORDER BY ts/60`, id, from.Unix(), to.Unix())
	if len(got) == 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("minute rows differ from raw: got %v, want %v", got, want)
	}
}

func TestS3_A4_HubRestartAndNetworkLoss(t *testing.T) {
	s := newScenario(t)
	agents := make([]*hostmetricstest.FakeAgent, 10)
	defer func() {
		if t.Failed() {
			for _, a := range agents {
				if a != nil {
					t.Log(a.Name, a.Replies())
				}
			}
		}
	}()
	sendAll := func() {
		ids := make([]string, len(agents))
		for i, a := range agents {
			ids[i] = sendSamples(t, a, false, hostmetricstest.Generate(s.h.Clock().Now().Unix(), 0, 0))
		}
		s.settle(func() bool {
			for i, a := range agents {
				if !hasAck(a, ids[i]) || s.status(a.ServerID) != "online" {
					return false
				}
			}
			return true
		})
	}
	for i := range agents {
		agents[i] = s.fake("restart-" + strconv.Itoa(i))
	}
	sendAll()
	for _, a := range agents {
		a.Cut()
	}
	s.h.RestartAfter(5 * time.Minute)
	s.step(30 * time.Second)
	for _, a := range agents {
		if err := a.Connect(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	sendAll()
	s.h.SetOnline(false)
	if s.hook.app.Netcheck.Confirm(t.Context()) {
		t.Fatal("fake network stayed online")
	}
	for _, a := range agents {
		a.DropFrames(true)
	}
	for range 10 {
		for _, a := range agents {
			_, _ = a.Send(t.Context(), false, []hostmetricstest.Sample{hostmetricstest.Generate(s.h.Clock().Now().Unix(), 0, 0)})
		}
		s.step(30 * time.Second)
	}
	if s.incidents("", "") != 0 {
		t.Fatal("offline incident during network loss")
	}
	s.h.SetOnline(true)
	if !s.hook.app.Netcheck.Confirm(t.Context()) {
		t.Fatal("fake network stayed offline")
	}
	s.step(110 * time.Second)
	for _, a := range agents {
		a.DropFrames(false)
	}
	sendAll()
	s.step(10 * time.Second)
	if s.incidents("", "") != 0 {
		t.Fatal("offline incident across restart or network recovery")
	}
}

func TestS3_A6_CrashRebuildsAcknowledgedMinutes(t *testing.T) {
	s := newScenario(t)
	agents := []*hostmetricstest.FakeAgent{s.fake("crash-one"), s.fake("crash-two")}
	minute := s.h.Clock().Now().Truncate(time.Minute)
	for i := range 2 {
		for _, a := range agents {
			ts := minute.Unix() + int64(i)*10
			req := sendSamples(t, a, false, hostmetricstest.Generate(ts, 2, 0), hostmetricstest.Generate(ts+5, 2, 0))
			s.awaitAck(a, req)
		}
	}
	for _, a := range agents {
		sendSamples(t, a, false, hostmetricstest.Generate(minute.Unix()+20, 2, 0))
	}
	if len(s.h.Read(t, "SELECT server_id FROM metrics_1m WHERE ts=?", minute.Unix())) != 0 {
		t.Fatal("crash fixture minute was already rolled up")
	}
	for _, a := range agents {
		a.Cut()
	}
	s.h.RestartFromWAL()
	for _, a := range agents {
		acked := s.h.Read(t, "SELECT ts FROM metrics_raw WHERE server_id=? ORDER BY ts", a.ServerID)
		if len(acked) != 4 {
			t.Fatal(a.ServerID, acked)
		}
		for i, row := range acked {
			if row["ts"] != minute.Unix()+int64(i)*5 {
				t.Fatal(a.ServerID, acked)
			}
		}
		if err := a.Connect(t.Context()); err != nil {
			t.Fatal(err)
		}
		backlog := append(a.Unacked(), hostmetricstest.Generate(minute.Unix()+15, 2, 0), hostmetricstest.Generate(minute.Unix()+20, 2, 0))
		backlog = hostmetricstest.ReplaySamples(backlog)
		req := sendSamples(t, a, true, backlog...)
		s.awaitAck(a, req)
	}
	s.step(minute.Add(134 * time.Second).Sub(s.h.Clock().Now()))
	wait(t, func() bool {
		return s.h.Read(t, "SELECT minute_done FROM metrics_state")[0]["minute_done"].(int64) >= minute.Unix()-60
	})
	s.h.Clock().Advance(15 * time.Second)
	wait(t, func() bool {
		return len(s.h.Read(t, "SELECT server_id FROM metrics_1m WHERE ts=?", minute.Unix())) == 2
	})
	for _, a := range agents {
		requireMatchingMinutes(t, s.h, a.ServerID, minute, minute.Add(time.Minute))
		if rows := s.h.Read(t, "SELECT ts FROM metrics_raw WHERE server_id=? ORDER BY ts", a.ServerID); len(rows) != 5 {
			t.Fatal(rows)
		}
	}
}

func TestS3_A7_S3_GW_3_WorkspaceAndServerLifecycle(t *testing.T) {
	s := newScenario(t)
	a := s.fake("lifecycle")
	id := a.ServerID
	path := s.base + "/servers/" + id
	req := sendSamples(t, a, false, hostmetricstest.Generate(s.h.Clock().Now().Unix(), 2, 0))
	s.awaitAck(a, req)
	a.Cut()
	// Offline comes about 95 s after the cut; under -race on CI the 10 s status check misses ticks, so the
	// budget leaves room for that. The exact timing is not what this scenario checks.
	s.until(3*time.Minute, func() bool { return s.status(id) == "offline" && s.incidents(id, "open") == 1 })
	r := s.f.Dev.Do(http.MethodPost, path+"/rotate-token", nil, apptest.Confirm("server.rotate_token", id))
	wantHTTP(t, r, 200)
	var issue struct {
		Code string `json:"enroll_code"`
	}
	r.Decode(&issue)
	if s.status(id) != "pending" {
		t.Fatal("rotation did not set pending")
	}
	if rows := s.h.Read(t, "SELECT last_reason FROM incidents WHERE source_id=? AND state='resolved'", id); len(rows) != 1 || rows[0]["last_reason"] != "token rotated" {
		t.Fatal(rows)
	}
	_, token := s.enroll(issue.Code, "lifecycle")
	wire := s.h.WireAgent(t, token)
	agent := hostmetricstest.Wrap(t, wire, s.h.Clock(), "lifecycle", id)
	if err := agent.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	req = sendSamples(t, agent, false, hostmetricstest.Generate(s.h.Clock().Now().Unix(), 2, 0))
	s.awaitAck(agent, req)
	workspacePath := "/api/watchet/workspaces/" + s.f.W.ID
	// Send without advancing the batch clock so suspension wins before the write.
	sendSamples(t, agent, false, hostmetricstest.Generate(s.h.Clock().Now().Unix(), 2, 0))
	wantHTTP(t, s.f.Adm.Do(http.MethodPost, workspacePath+"/suspend", nil, apptest.Confirm("workspace.suspend", s.f.W.ID)), 200)
	select {
	case <-agent.Closed():
	case <-time.After(2 * time.Second):
		t.Fatal("workspace suspension did not close the session")
	}
	if gatewaytest.CloseCode(agent.CloseError()) != 4003 {
		t.Fatal(agent.CloseError())
	}
	agent.Cut()
	s.step(8 * time.Second)
	if n := len(s.h.Read(t, "SELECT ts FROM metrics_raw WHERE server_id=?", id)); n != 2 {
		t.Fatalf("stored %d raw rows, want two before suspension", n)
	}
	wantHTTP(t, s.f.Adm.Do(http.MethodPost, workspacePath+"/resume", nil, apptest.Confirm("workspace.resume", s.f.W.ID)), 200)
	s.step(10 * time.Minute)
	if s.incidents(id, "open") != 0 {
		t.Fatal("new offline incident during workspace grace")
	}
	if err := agent.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	req = sendSamples(t, agent, false, hostmetricstest.Generate(s.h.Clock().Now().Unix(), 2, 0))
	s.awaitAck(agent, req)
	if s.status(id) != "online" || s.incidents(id, "open") != 0 {
		t.Fatal("agent did not return online during workspace grace")
	}
	wantHTTP(t, s.f.Dev.Do(http.MethodDelete, path, nil, apptest.Confirm("server.delete", id)), 204)
	wantHTTP(t, s.f.Obs.Do(http.MethodGet, path+"/latest", nil), 404)
	assertNoMetrics(t, s.h, id)

	for _, name := range []string{"purge-one", "purge-two"} {
		entry := s.fake(name)
		req := sendSamples(t, entry, false, hostmetricstest.Generate(s.h.Clock().Now().Unix(), 2, 0))
		s.awaitAck(entry, req)
	}
	wantHTTP(t, s.f.Adm.Do(http.MethodPost, workspacePath+"/delete", nil, apptest.Confirm("workspace.delete", s.f.W.ID)), 200)
	s.h.Exec(t, "UPDATE workspaces SET purge_at=? WHERE id=?", s.h.Clock().Now().UnixMilli(), s.f.W.ID)
	s.h.AwaitHourlyMetrics(t)
	wait(t, func() bool {
		if err := s.h.RunJob("maintenance_hourly"); err != nil {
			if errors.Is(err, jobs.ErrRunning) {
				return false
			}
			t.Fatal(err)
		}
		return true
	})
	if s.h.Read(t, "SELECT purged_ms FROM workspaces WHERE id=?", s.f.W.ID)[0]["purged_ms"] == nil {
		t.Fatal("workspace maintenance did not complete purge")
	}
	assertNoMetrics(t, s.h, "")
}

func assertNoMetrics(t *testing.T, h *apptest.Hub, id string) {
	t.Helper()
	for _, table := range []string{"metrics_raw", "metrics_1m", "metrics_1h", "disk_metrics_1m", "disk_metrics_1h", "temp_metrics_1m", "temp_metrics_1h", "container_metrics_1m", "container_metrics_1h", "fan_metrics_1m", "fan_metrics_1h", "server_containers", "rollup_dirty"} {
		if rows := h.Read(t, "SELECT server_id FROM "+table+" WHERE server_id=? OR ?=''", id, id); len(rows) != 0 {
			t.Fatalf("%s: %d rows left", table, len(rows))
		}
	}
}

func TestS3_A8_ReplayDoesNotDelayLive(t *testing.T) {
	s := newScenario(t)
	agents := make([]*hostmetricstest.FakeAgent, 10)
	defer func() {
		if t.Failed() {
			for _, a := range agents {
				if a != nil {
					t.Log(a.Name, a.Replies())
				}
			}
		}
	}()
	for i := range agents {
		agents[i] = s.fake("replay-" + strconv.Itoa(i))
	}
	start := s.h.Clock().Now()
	backlog := make([]hostmetricstest.Sample, 4320)
	for i := range backlog {
		backlog[i] = hostmetricstest.Generate(start.Add(-6*time.Hour+time.Duration(i)*5*time.Second).Unix(), 2, 0)
	}
	for offset := 0; offset < len(backlog); offset += 100 {
		replay := sendSamples(t, agents[0], true, backlog[offset:min(offset+100, len(backlog))]...)
		ids := make([]string, len(agents))
		if offset%200 == 0 {
			for i, a := range agents {
				ids[i] = sendSamples(t, a, false, hostmetricstest.Generate(s.h.Clock().Now().Unix(), 2, 0))
			}
		}
		s.settle(func() bool {
			for i, id := range ids {
				if id != "" && !hasAck(agents[i], id) {
					return false
				}
			}
			return hasAck(agents[0], replay)
		})
	}
	if elapsed := s.h.Clock().Now().Sub(start); elapsed > 10*time.Minute {
		t.Fatal("replay took", elapsed)
	}
	if got := s.h.Read(t, "SELECT count(*) AS n FROM metrics_raw WHERE server_id=? AND ts<?", agents[0].ServerID, start.Unix())[0]["n"]; got != int64(4320) {
		t.Fatal(got)
	}
	var live []time.Duration
	for _, agent := range agents {
		for _, reply := range agent.Replies() {
			if reply.Code != "" {
				t.Fatal(reply)
			}
			if !reply.Replay {
				live = append(live, reply.Latency)
			}
		}
	}
	slices.Sort(live)
	if len(live) != 220 {
		t.Fatalf("found %d live acks, want 220", len(live))
	}
	p99, worst := live[(99*len(live)+99)/100-1], live[len(live)-1]
	t.Logf("replayed 4320 samples in %s, %d live acks at p99 %s and max %s", s.h.Clock().Now().Sub(start), len(live), p99, worst)
	if p99 > 7*time.Second || worst > 12*time.Second {
		t.Fatal("live ack latency series", live)
	}
}
