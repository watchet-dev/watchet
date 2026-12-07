//go:build itest

package acceptance

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/test/hubtest"
)

// botAPI is a fake Telegram Bot API on loopback. Mode decides each answer: "ok", "fail" (HTTP 500) or "hold"
// (keep the request open until the client goes away).
type botAPI struct {
	server  *httptest.Server
	mu      sync.Mutex
	mode    string
	texts   []string // every request's text, in arrival order
	results []bool   // whether that request was answered ok
	arrived chan struct{}
}

func newBotAPI(t *testing.T) *botAPI {
	b := &botAPI{mode: "ok", arrived: make(chan struct{}, 64)}
	b.server = httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(b.server.Close)
	return b
}

func (b *botAPI) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		Text      string `json:"text"`
		ParseMode string `json:"parse_mode"`
	}
	_ = json.Unmarshal(raw, &body)
	b.mu.Lock()
	mode := b.mode
	b.texts = append(b.texts, body.ParseMode+"|"+body.Text)
	b.results = append(b.results, mode == "ok" && strings.HasSuffix(r.URL.Path, "/sendMessage"))
	b.mu.Unlock()
	b.arrived <- struct{}{}
	switch mode {
	case "hold":
		<-r.Context().Done()
		return
	case "fail":
		http.Error(w, `{"ok":false,"error_code":500,"description":"fixture"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
}

func (b *botAPI) setMode(mode string) {
	b.mu.Lock()
	b.mode = mode
	b.mu.Unlock()
}

func (b *botAPI) snapshot() (texts []string, ok []bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.texts...), append([]bool(nil), b.results...)
}

// await waits for the next request and returns how long it took.
func (b *botAPI) await(t *testing.T, budget time.Duration) time.Duration {
	t.Helper()
	start := time.Now()
	select {
	case <-b.arrived:
		return time.Since(start)
	case <-time.After(budget):
		t.Fatalf("no Bot API request within %s", budget)
		return 0
	}
}

// quiet fails when a request arrives within d.
func (b *botAPI) quiet(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-b.arrived:
		texts, _ := b.snapshot()
		t.Fatalf("unexpected Bot API request: %q", texts)
	case <-time.After(d):
	}
}

type alertHub struct {
	h     *hubtest.Hub
	admin *http.Client
	bot   *botAPI
	base  string
}

// alertingHub starts the alerttest binary with a fake Bot API, a workspace the admin develops in, no network
// check targets (always online), and one default Telegram channel. It returns before any message is sent.
func alertingHub(t *testing.T, extraEnv ...string) alertHub {
	t.Helper()
	bot := newBotAPI(t)
	h := hubtest.New(t, "watchet-alerttest")
	h.Env = append(h.Env, "WATCHET_TELEGRAM_API_URL="+bot.server.URL)
	h.Env = append(h.Env, extraEnv...)
	h.StartReady(5 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	h.Do(admin, "PATCH", api+"/settings", map[string]string{"netcheck_targets": ""}).Want(t, 200, "")
	w := createWorkspace(h, admin, "alerts")
	h.Do(admin, "POST", api+"/w/"+w.Slug+"/members/self", map[string]string{"role": "developer"},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "member.self", w.ID)).Want(t, 200, "")
	a := alertHub{h: h, admin: admin, bot: bot, base: api + "/w/" + w.Slug}
	var ch struct {
		ID     string
		Config map[string]string
	}
	h.Do(admin, "POST", a.base+"/channels", map[string]any{"name": "Ops", "type": "telegram", "config": map[string]any{
		"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZacceptance", "chat_id": -1001,
	}}).Want(t, 201, "").Decode(t, &ch)
	if ch.Config["bot_token"] != "••••ance" {
		t.Fatalf("token not masked: %q", ch.Config["bot_token"])
	}
	return a
}

func (a alertHub) alert(t *testing.T, action, severity string) {
	t.Helper()
	a.h.Do(a.admin, "POST", a.base+"/t-alert/"+action, map[string]any{
		"source_id": "probe", "name": "Probe", "kind": "test_down", "severity": severity, "reason": "fixture down",
	}).Want(t, 200, "")
}

type delivery struct {
	ID, Event, State string
	Attempts         int
}

func (a alertHub) deliveries(t *testing.T) []delivery {
	t.Helper()
	var page struct{ Items []delivery }
	a.h.Do(a.admin, "GET", a.base+"/notifications", nil).Want(t, 200, "").Decode(t, &page)
	return page.Items
}

// waitSent waits until no delivery is pending: the Bot API answer arrives before the hub records it.
func (a alertHub) waitSent(t *testing.T) []delivery {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ds := a.deliveries(t)
		pending := false
		for _, d := range ds {
			pending = pending || d.State == "pending"
		}
		if !pending || time.Now().After(deadline) {
			return ds
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitRetry waits until the failed first attempt is recorded and the row waits for its retry.
func (a alertHub) waitRetry(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ds := a.deliveries(t)
		if len(ds) == 1 && ds[0].State == "pending" && ds[0].Attempts == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("first attempt not recorded: %+v", ds)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestS1_A1_S1_1_AlertEndToEnd(t *testing.T) {
	a := alertingHub(t)
	var test struct{ OK bool }
	channels := struct{ Items []struct{ ID string } }{}
	a.h.Do(a.admin, "GET", a.base+"/channels", nil).Want(t, 200, "").Decode(t, &channels)
	a.h.Do(a.admin, "POST", a.base+"/channels/"+channels.Items[0].ID+"/test", nil).Want(t, 200, "").Decode(t, &test)
	a.bot.await(t, time.Second)
	if texts, _ := a.bot.snapshot(); !test.OK || len(texts) != 1 || !strings.HasPrefix(texts[0], "MarkdownV2|") {
		t.Fatalf("test send ok=%v requests=%q", test.OK, texts)
	}

	a.alert(t, "open", "warning")
	if took := a.bot.await(t, 10*time.Second); took > 10*time.Second {
		t.Fatalf("opened message took %s", took)
	}
	a.alert(t, "open", "critical")
	a.bot.await(t, 10*time.Second)
	a.alert(t, "open", "critical")
	a.bot.quiet(t, 2*time.Second)
	a.alert(t, "resolve", "critical")
	a.bot.await(t, 10*time.Second)

	sent := 0
	for _, d := range a.waitSent(t) {
		if d.State == "sent" {
			sent++
		}
	}
	if sent != 4 {
		t.Fatalf("sent deliveries = %d, want 4", sent)
	}
	var incidents struct {
		Items []struct {
			State      string
			EventCount int `json:"event_count"`
		}
	}
	a.h.Do(a.admin, "GET", a.base+"/incidents?kind=test_down", nil).Want(t, 200, "").Decode(t, &incidents)
	if len(incidents.Items) != 1 || incidents.Items[0].State != "resolved" || incidents.Items[0].EventCount != 3 {
		t.Fatalf("incident = %+v", incidents.Items)
	}
	texts, _ := a.bot.snapshot()
	if !strings.Contains(texts[3], "resolved") && !strings.Contains(strings.ToLower(texts[3]), "recovered") {
		t.Fatalf("last message is not the recovery: %q", texts[3])
	}
}

func TestS1_A2_S1_2_CrashDuringDelivery(t *testing.T) {
	a := alertingHub(t)
	a.bot.setMode("hold")
	a.alert(t, "open", "warning")
	a.bot.await(t, 10*time.Second)
	before := a.deliveries(t)
	if len(before) != 1 || before[0].State != "pending" {
		t.Fatalf("deliveries before the crash = %+v", before)
	}
	a.h.Kill()
	a.bot.setMode("ok")
	a.h.StartReady(5 * time.Second)
	a.bot.await(t, 15*time.Second)
	texts, _ := a.bot.snapshot()
	if len(texts) != 2 || texts[0] != texts[1] {
		t.Fatalf("redelivery differs or repeats: %q", texts)
	}
	ds := a.waitSent(t)
	if len(ds) != 1 || ds[0].ID != before[0].ID || ds[0].State != "sent" || ds[0].Attempts != 1 {
		t.Fatalf("deliveries after crash = %+v, want the same row %s sent once", ds, before[0].ID)
	}
	a.bot.quiet(t, 2*time.Second)
}

func TestS1_A3_FailingChannelAndRestart(t *testing.T) {
	a := alertingHub(t)
	a.bot.setMode("fail")
	a.alert(t, "open", "warning")
	a.bot.await(t, 10*time.Second)
	a.waitRetry(t)
	a.h.Stop()
	a.bot.setMode("ok")
	a.h.StartReady(5 * time.Second)
	a.h.Login(a.admin, hubtest.Email, hubtest.Password)
	a.alert(t, "resolve", "warning")
	a.bot.await(t, 10*time.Second)
	a.bot.quiet(t, 12*time.Second)
	texts, ok := a.bot.snapshot()
	delivered := []string{}
	for i, text := range texts {
		if ok[i] {
			delivered = append(delivered, text)
		}
	}
	if len(delivered) != 1 || !strings.Contains(strings.ToLower(delivered[0]), "recovered") {
		t.Fatalf("delivered messages = %q", delivered)
	}
}

func TestS1_A7_RestoreSkipsPendingAlerts(t *testing.T) {
	a := alertingHub(t)
	a.bot.setMode("fail")
	a.alert(t, "open", "warning")
	a.bot.await(t, 10*time.Second)
	a.waitRetry(t)
	var backup struct{ Name string }
	a.h.Do(a.admin, "POST", api+"/self-backups", nil).Want(t, 201, "").Decode(t, &backup)
	a.h.Stop()
	archive := a.h.Dir + "/backups/" + backup.Name
	cli(t, a.h, "", 0, "1 pending notification skipped", "backup", "restore", archive)
	a.bot.setMode("ok")
	a.h.StartReady(5 * time.Second)
	a.bot.quiet(t, 15*time.Second)
}
