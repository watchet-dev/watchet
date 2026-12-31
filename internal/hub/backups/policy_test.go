package backups_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/proto"
)

const maintenanceCommand = "backup.maintain"

type backupAlertSpy struct {
	mu    sync.Mutex
	kinds []string
	links map[string]string
	// reasons holds the last reason of each kind.
	reasons map[string]string
	// engine also gets the state events when it is set, for what stays open.
	engine alerting.Opener
	alerting.Opener
}

func (s *backupAlertSpy) useEngine(engine alerting.Opener) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.engine = engine
}

func (s *backupAlertSpy) next() alerting.Opener {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.engine
}

func (s *backupAlertSpy) Open(ctx context.Context, tx *db.Tx, event alerting.Event) error {
	s.record(event.Kind)
	s.recordLink(event)
	if engine := s.next(); engine != nil {
		return engine.Open(ctx, tx, event)
	}
	return nil
}

func (s *backupAlertSpy) Resolve(ctx context.Context, tx *db.Tx, event alerting.Event) error {
	s.record("resolved:" + event.Kind)
	if engine := s.next(); engine != nil {
		return engine.Resolve(ctx, tx, event)
	}
	return nil
}

func (s *backupAlertSpy) Notify(_ context.Context, _ *db.Tx, event alerting.Event) error {
	s.record(event.Kind)
	s.recordLink(event)
	return nil
}

func (s *backupAlertSpy) ResolveAll(_ context.Context, _ *db.Tx, source, _, _ string) error {
	s.record("resolved:" + source)
	return nil
}

func (s *backupAlertSpy) record(kind string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kinds = append(s.kinds, kind)
}

func (s *backupAlertSpy) recordLink(event alerting.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.links == nil {
		s.links, s.reasons = map[string]string{}, map[string]string{}
	}
	s.links[event.Kind] = event.URL
	s.reasons[event.Kind] = event.Reason
}

// reason is the text of the last alert of a kind.
func (s *backupAlertSpy) reason(kind string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reasons[kind]
}

// link is the page the last alert of a kind points to.
func (s *backupAlertSpy) link(kind string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.links[kind]
}

func (s *backupAlertSpy) count(kind string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, k := range s.kinds {
		if k == kind {
			count++
		}
	}
	return count
}

type policyModule struct {
	storageModule
	app  *app.App
	spy  *backupAlertSpy
	free *atomic.Int64
	// inodes 0 is a file system without a limit on them.
	inodes, freeInodes atomic.Int64
	minKeepDays        int
}

func (m *policyModule) Register(a *app.App, r *httpx.Router) error {
	m.app = a
	if err := m.storageModule.Register(a, r); err != nil {
		return err
	}
	var opener alerting.Opener
	if m.spy != nil {
		opener = m.spy
	}
	days := m.minKeepDays
	if days == 0 {
		days = 14
	}
	return m.storage.RegisterPolicy(backups.PolicyConfig{
		MinKeepDays: days, MinFreeGB: 5,
		Space:  func(string) (int64, int64, error) { return m.free.Load(), 100 << 30, nil },
		Inodes: func(string) (int64, int64, error) { return m.freeInodes.Load(), m.inodes.Load(), nil },
	}, a.Alerting, a.Jobs, a.SelfBackup, opener)
}

func newPolicyFixture(t *testing.T) (storageFixture, *policyModule) {
	t.Helper()
	m := &policyModule{storageModule: storageModule{dir: t.TempDir()}, spy: &backupAlertSpy{}, free: &atomic.Int64{}}
	m.free.Store(50 << 30)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(m))
	f := enrollStorageFixture(t, h, m.dir)
	f.do(t, "POST", "?create=true", nil, 200)
	return f, m
}

func waitPolicy(t *testing.T, condition func() bool) {
	t.Helper()
	// A guard against hangs, not a speed limit: under -race on CI a scheduled housekeeping run that holds the job
	// outlasts 2 s.
	end := time.Now().Add(30 * time.Second)
	for !condition() {
		if time.Now().After(end) {
			t.Fatal("policy state did not change")
		}
		time.Sleep(time.Millisecond)
	}
}

func connectPolicyAgent(t *testing.T, f storageFixture, m *policyModule) *gatewaytest.Agent {
	t.Helper()
	a := f.hub.WireAgent(t, f.token)
	// A guard against hangs, not a speed limit: tests with restic run side by side.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := a.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.hub.Clock()), Type: "hello", TS: f.hub.Clock().Now().Unix(),
		Data: []byte(`{"agent_version":"1.2.3","protocol":{"min":1,"max":2},"host":{"hostname":"pi","tz":"UTC"},"capabilities":["backup"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	if frame, err := a.Receive(ctx); err != nil || frame.Type != "welcome" {
		t.Fatalf("welcome %v, %v", frame.Type, err)
	}
	waitPolicy(t, func() bool { return m.app.Gateway.Connected(f.server) })
	return a
}

func TestS5_POL_2_S5_POL_3_S5_POL_4_S5_POL_6_S5_POL_7_WindowsAndFloor(t *testing.T) {
	f, m := newPolicyFixture(t)
	const kind = "backup_unexpected_delete"
	old := nameOf("old")
	f.do(t, "DELETE", "snapshots/"+old, nil, 200)
	f.do(t, "POST", "snapshots/"+old, strings.NewReader("old"), 200)
	f.do(t, "DELETE", "snapshots/"+old, nil, 403)
	f.do(t, "DELETE", "snapshots/"+old, nil, 403)
	if m.spy.count(kind) != 1 {
		t.Fatal("unexpected delete was not throttled")
	}
	f.hub.Clock().Advance(15 * 24 * time.Hour)
	recent := nameOf("recent")
	f.do(t, "POST", "snapshots/"+recent, strings.NewReader("recent"), 200)
	a := connectPolicyAgent(t, f, m)
	id, err := m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{Redeliver: true})
	if err != nil {
		t.Fatal(err)
	}
	f.do(t, "DELETE", "snapshots/"+recent, nil, 403)
	f.do(t, "DELETE", "snapshots/"+old, nil, 200)
	f.do(t, "DELETE", "snapshots/"+old, nil, 200)
	trash := filepath.Join(f.root, "restic-trash", f.server, f.hub.Clock().Now().UTC().Format("2006-01-02"), "snapshots", old)
	meta, err := os.Stat(trash)
	if err != nil || meta.Size() != 3 || meta.ModTime().Equal(f.hub.Clock().Now()) {
		t.Fatalf("trash metadata = %v, %v", meta, err)
	}
	rows := f.hub.Read(t, "SELECT window_command_id FROM backup_repos WHERE server_id=?", f.server)
	if rows[0]["window_command_id"] != id || m.spy.count(kind) != 2 {
		t.Fatalf("window = %v, alerts %d", rows, m.spy.count(kind))
	}
	a.Disconnect()
	// restic goes on deleting when the hub is back: its command still runs.
	f.hub.Restart()
	index := nameOf("index")
	f.do(t, "POST", "index/"+index, strings.NewReader("index"), 200)
	f.do(t, "DELETE", "index/"+index, nil, 200)
	f.do(t, "DELETE", "snapshots/"+recent, nil, 403)
	if m.spy.count(kind) != 2 {
		t.Fatalf("%d alerts after a restart during the maintenance", m.spy.count(kind))
	}
	f.hub.Exec(t, "UPDATE agent_commands SET state='failed',finished_ms=1 WHERE id=?", id)
	f.hub.Restart()
	f.do(t, "POST", "index/"+index, strings.NewReader("index"), 200)
	f.do(t, "DELETE", "index/"+index, nil, 403)
	rows = f.hub.Read(t, "SELECT window_close_ms FROM backup_repos WHERE server_id=?", f.server)
	if rows[0]["window_close_ms"] == nil {
		t.Fatal("restart did not close the window of a command that ended")
	}
}

func TestS5_POL_5_S5_POL_8_BrakeAndSingleWindowAllowance(t *testing.T) {
	f, m := newPolicyFixture(t)
	for _, item := range []struct {
		name string
		size int64
	}{
		{"one", 100 << 20}, {"two", 1}, {"three", 1},
	} {
		name := nameOf(item.name)
		path := filepath.Join(f.root, "restic", f.server, "index", name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, item.size); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.storage.RescanStorage(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := connectPolicyAgent(t, f, m)
	send := func() {
		t.Helper()
		if _, err := m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{Redeliver: true}); err != nil {
			t.Fatal(err)
		}
	}
	send()
	f.do(t, "DELETE", "index/"+nameOf("one"), nil, 200)
	f.do(t, "DELETE", "index/"+nameOf("two"), nil, 403)
	f.do(t, "DELETE", "index/"+nameOf("three"), nil, 403)
	if m.spy.count("backup_mass_delete") != 1 {
		t.Fatal("brake did not emit exactly one alert")
	}
	a.Disconnect()
	f.hub.Exec(t, "UPDATE agent_commands SET state='failed',finished_ms=1 WHERE finished_ms IS NULL")
	f.hub.Restart()
	f.hub.Exec(t, "UPDATE backup_repos SET large_cleanup_allowed=1 WHERE server_id=?", f.server)
	a = connectPolicyAgent(t, f, m)
	send()
	f.do(t, "DELETE", "index/"+nameOf("two"), nil, 200)
	rows := f.hub.Read(t, "SELECT window_allowed, large_cleanup_allowed FROM backup_repos WHERE server_id=?", f.server)
	if rows[0]["window_allowed"] != int64(1) || rows[0]["large_cleanup_allowed"] != int64(0) {
		t.Fatalf("allowance = %v", rows)
	}
	a.Disconnect()
}

func TestS5_BUD_1_S5_BUD_2_S5_BUD_4_S5_BUD_5_StorageAdmission(t *testing.T) {
	f, m := newPolicyFixture(t)
	name := nameOf("data")
	f.do(t, "POST", "index/"+name, strings.NewReader("data"), 200)
	if err := f.hub.RunJob("backups_flush"); err != nil {
		t.Fatal(err)
	}
	rows := f.hub.Read(t, "SELECT used_bytes,trash_bytes FROM backup_repos WHERE server_id=?", f.server)
	if rows[0]["used_bytes"] != int64(4096) || rows[0]["trash_bytes"] != int64(0) {
		t.Fatalf("flushed counters = %v", rows)
	}
	f.hub.Exec(t, "UPDATE workspaces SET limit_backup_gb=0 WHERE slug='matrix-w'")
	raw, _ := f.do(t, "POST", "index/"+nameOf("over"), strings.NewReader("over"), 507)
	if !strings.Contains(string(raw), "storage_quota") {
		t.Fatalf("quota response = %s", raw)
	}
	other, token := f.hub.Enroll(t, "matrix-w2")
	g := f
	g.server, g.token = other, token
	g.do(t, "POST", "?create=true", nil, 200)
	g.do(t, "POST", "index/"+name, strings.NewReader("data"), 200)
	m.free.Store(10 << 30)
	raw, _ = g.do(t, "POST", "index/"+nameOf("reserve"), strings.NewReader("reserve"), 507)
	if !strings.Contains(string(raw), "storage_reserve") {
		t.Fatalf("reserve response = %s", raw)
	}
	m.free.Add(-1)
	if err := f.hub.RunJob("backups_storage"); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if m.spy.count("backup_storage_low") == 0 {
		t.Fatal("missing low space alert")
	}
	m.free.Store(50 << 30)
	if err := f.hub.RunJob("backups_storage"); err != nil {
		t.Fatal(err)
	}
	if m.spy.count("resolved:backup_storage_low") == 0 {
		t.Fatal("missing reserve recovery")
	}
}

// TestS5_A6_S5_6_QuotaBoundaryAndIsolation stands in for a restic run over 1 GiB (owner 2026-12-16): the quota
// counts what the workspace stores and has in flight, admits an upload that ends exactly at the limit and refuses
// one byte more, and a slow upload of one workspace holds up no upload of another.
func TestS5_A6_S5_6_QuotaBoundaryAndIsolation(t *testing.T) {
	f, m := newPolicyFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET limit_backup_gb=1 WHERE slug='matrix-w'")
	repo := filepath.Join(f.root, "restic", f.server)
	// A sparse file counts as 1 GiB less two blocks without writing them; each small upload counts a block (S5-BUD-6).
	if err := os.WriteFile(filepath.Join(repo, "stored"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(repo, "stored"), 1<<30-2*4096); err != nil {
		t.Fatal(err)
	}
	if err := m.storage.RescanStorage(t.Context()); err != nil {
		t.Fatal(err)
	}
	slowBody := strings.Repeat("s", 32)
	body, writer := io.Pipe()
	slow, err := f.request(t.Context(), "POST", "data/"+nameOf(slowBody), body)
	if err != nil {
		t.Fatal(err)
	}
	slow.ContentLength = int64(len(slowBody))
	status := make(chan int, 1)
	go func() {
		res, err := f.client.Do(slow)
		if err != nil {
			status <- 0
			return
		}
		_ = res.Body.Close()
		status <- res.StatusCode
	}()
	waitPolicy(t, func() bool {
		entries, _ := os.ReadDir(filepath.Join(repo, ".tmp"))
		return len(entries) == 1
	})
	g := f
	g.server, g.token = f.hub.Enroll(t, "matrix-w2")
	g.do(t, "POST", "?create=true", nil, 200)
	g.do(t, "POST", "data/"+nameOf("other workspace"), strings.NewReader("other workspace"), 200)
	over := strings.Repeat("o", 4097)
	if raw, _ := f.do(t, "POST", "data/"+nameOf(over), strings.NewReader(over), 507); !strings.Contains(string(raw), "storage_quota") {
		t.Fatalf("quota response = %s", raw)
	}
	exact := strings.Repeat("e", 32)
	f.do(t, "POST", "data/"+nameOf(exact), strings.NewReader(exact), 200)
	if _, err := io.WriteString(writer, slowBody); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	if got := <-status; got != 200 {
		t.Fatalf("slow upload status = %d", got)
	}
	f.do(t, "POST", "data/"+nameOf("x"), strings.NewReader("x"), 507)
}

func TestS5_ALR_1_S5_ALR_2_BackupAlertRegistration(t *testing.T) {
	_, m := newPolicyFixture(t)
	for _, name := range []string{"backup_job", "backup_repo"} {
		if resolver, ok := m.app.Alerting.Source(name); !ok || resolver == nil {
			t.Fatalf("missing alert source %s", name)
		}
	}
	for _, name := range []string{"backup_failed", "backup_missed", "backup_check_failed", "backup_maintenance_failed", "backup_unexpected_delete", "backup_mass_delete", "backup_large_cleanup_allowed", "backup_retention_lowered", "backup_read_access", "backup_storage_low"} {
		if kind, ok := m.app.Alerting.Kind(name); !ok || !kind.DefaultOn {
			t.Fatalf("missing default alert kind %s", name)
		}
	}
}

func TestS5_2_StorageStreamingAllocation(t *testing.T) {
	f, _ := newPolicyFixture(t)
	const size = 128 << 20
	digest := sha256.New()
	if _, err := io.Copy(digest, io.LimitReader(repeatZero{}, size)); err != nil {
		t.Fatal(err)
	}
	path := "data/" + hex.EncodeToString(digest.Sum(nil))
	req, err := f.request(t.Context(), http.MethodPost, path, io.LimitReader(repeatZero{}, size))
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = size
	get, err := f.request(t.Context(), http.MethodGet, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*http.Request{req, get} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		res, err := f.client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		runtime.ReadMemStats(&after)
		want := int64(0)
		if r.Method == http.MethodGet {
			want = size
		}
		if err != nil || n != want || res.StatusCode != 200 || !raceEnabled && after.TotalAlloc-before.TotalAlloc >= 2<<20 {
			t.Fatalf("%s 128 MiB: status %d, read %d, allocated %d bytes, %v", r.Method, res.StatusCode, n, after.TotalAlloc-before.TotalAlloc, err)
		}
	}
}

func TestS5_POL_2_ResultClosesOnlyItsWindow(t *testing.T) {
	f, m := newPolicyFixture(t)
	a := connectPolicyAgent(t, f, m)
	send := func() string {
		t.Helper()
		id, err := m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{Redeliver: true})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if frame, err := a.Receive(ctx); err != nil || frame.ID != id {
			t.Fatalf("maintenance command: %v %v", frame.Type, err)
		}
		return id
	}
	id := send()
	if _, err := m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{}); err == nil {
		t.Fatal("second maintenance command opened a concurrent window")
	}
	result := func(commandID string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := a.Send(ctx, proto.Envelope{
			V: 1, ID: db.NewID(f.hub.Clock()), Re: &commandID, Type: "command_result", TS: f.hub.Clock().Now().Unix(),
			Data: []byte(`{"name":"backup.maintain","ok":true,"result":{}}`),
		}); err != nil {
			t.Fatal(err)
		}
		// The session's startup redelivery may resend the maintenance command (Redeliver) after the test sent it;
		// the agent drops such a repeat by its ID, so the test skips it too.
		frame, err := a.Receive(ctx)
		for err == nil && frame.Type == "command" && frame.ID == id {
			frame, err = a.Receive(ctx)
		}
		if err != nil || frame.Type != "ack" {
			t.Fatalf("result ack: %v %v", frame.Type, err)
		}
	}
	other := db.NewID(f.hub.Clock())
	f.hub.Exec(t, "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created) VALUES (?,?,'backup.maintain','pending',1,?)", other, f.server, f.hub.Clock().Now().UnixMilli())
	result(other)
	rows := f.hub.Read(t, "SELECT window_close_ms FROM backup_repos WHERE server_id=?", f.server)
	if rows[0]["window_close_ms"] != nil {
		t.Fatal("a different command closed the window")
	}
	result(id)
	rows = f.hub.Read(t, "SELECT window_close_ms FROM backup_repos WHERE server_id=?", f.server)
	if rows[0]["window_close_ms"] != f.hub.Clock().Now().Add(10*time.Minute).UnixMilli() {
		t.Fatalf("close time = %v", rows)
	}
}

func TestS5_BUD_2_S5_BUD_3_DeadlineReleasesReservation(t *testing.T) {
	f, m := newPolicyFixture(t)
	const reserve = 10 << 30
	m.free.Store(reserve + 4096)
	reader, writer := io.Pipe()
	defer writer.Close()
	req, err := f.request(t.Context(), http.MethodPost, "index/"+nameOf("blocked"), reader)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = 16
	done := make(chan struct{})
	go func() {
		defer close(done)
		if response, err := f.client.Do(req); err == nil {
			_ = response.Body.Close()
		}
	}()
	if _, err := writer.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(f.root, "restic", f.server, ".tmp")
	waitForTempCount(t, tmp, 1)
	path := "index/" + nameOf("a")
	f.do(t, "POST", path, strings.NewReader("a"), 507)
	f.hub.Clock().Advance(15 * time.Minute)
	waitForTempCount(t, tmp, 0)
	_ = writer.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stalled request did not return")
	}
	f.do(t, "POST", path, strings.NewReader("a"), 200)
}

func TestS5_BUD_5_UnreadableRepositoryDoesNotStopTheStart(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	f, _ := newPolicyFixture(t)
	f.do(t, "POST", "index/"+nameOf("kept"), strings.NewReader("kept"), 200)
	if err := f.hub.RunJob("backups_flush"); err != nil {
		t.Fatal(err)
	}
	used := func() any {
		return f.hub.Read(t, "SELECT used_bytes FROM backup_repos WHERE server_id=?", f.server)[0]["used_bytes"]
	}
	before := used()
	for _, name := range []string{"index", ".tmp"} {
		folder := filepath.Join(f.root, "restic", f.server, name)
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(folder, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	}
	f.hub.Restart()
	g := f
	g.server, g.token = f.hub.Enroll(t, f.hub.Read(t, "SELECT slug FROM workspaces")[0]["slug"].(string))
	g.do(t, "POST", "?create=true", nil, 200)
	g.do(t, "POST", "index/"+nameOf("other"), strings.NewReader("other"), 200)
	if err := f.hub.RunJob("backups_flush"); err != nil {
		t.Fatal(err)
	}
	if after := used(); after != before || before == int64(0) {
		t.Fatalf("used bytes of the unreadable repository = %v, want the stored %v", after, before)
	}
}

func TestS5_BUD_5_RescanAndTrashReplacement(t *testing.T) {
	f, m := newPolicyFixture(t)
	agent := connectPolicyAgent(t, f, m)
	defer agent.Disconnect()
	if _, err := m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{Redeliver: true}); err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	names := []string{"alpha", "beta", "gamma", "delta"}
	for i := range 32 {
		rescan := make(chan error, 1)
		go func() { rescan <- m.storage.RescanStorage(t.Context()) }()
		data := names[random.IntN(len(names))]
		path := "index/" + nameOf(data)
		f.do(t, "POST", path, strings.NewReader(data), 200)
		if i%3 != 0 {
			f.do(t, "DELETE", path, nil, 200)
		}
		if err := <-rescan; err != nil {
			t.Fatal(err)
		}
	}
	if err := f.hub.RunJob("backups_flush"); err != nil {
		t.Fatal(err)
	}
	rows := f.hub.Read(t, "SELECT used_bytes,trash_bytes FROM backup_repos WHERE server_id=?", f.server)
	for _, measure := range []struct{ directory, column string }{{"restic", "used_bytes"}, {"restic-trash", "trash_bytes"}} {
		var size int64
		err := filepath.WalkDir(filepath.Join(f.root, measure.directory, f.server), func(_ string, entry os.DirEntry, err error) error {
			if err != nil || !entry.Type().IsRegular() {
				return err
			}
			info, err := entry.Info()
			if err == nil {
				size += max(info.Size(), 4096)
			}
			return err
		})
		if err != nil || rows[0][measure.column] != size {
			t.Fatalf("%s = %v, disk = %d, %v", measure.column, rows[0][measure.column], size, err)
		}
	}
}
