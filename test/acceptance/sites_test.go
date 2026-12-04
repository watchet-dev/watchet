//go:build itest

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/test/hubtest"
)

const sitesHost = "stage2-target.test"

type monitor struct {
	ID, Status string
	LastError  string `json:"last_error"`
}

func TestS2_A1_S2_3_OutageAndRecovery(t *testing.T) {
	t.Parallel()
	var fail atomic.Bool
	target := siteTarget(t, func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	a := siteAcceptance(t, true)
	site := a.add(t, target, nil)
	a.waitStatus(t, site.ID, "up", 40*time.Second)
	fail.Store(true)
	a.bot.await(t, 30*time.Second+2*time.Second+20*time.Second)
	if got := a.waitStatus(t, site.ID, "down", 2*time.Second); got.LastError != "status 503" {
		t.Fatalf("down error = %q", got.LastError)
	}
	if a.countIncidents(t, site.ID, "open") != 1 {
		t.Fatal("outage did not create exactly one open incident")
	}
	fail.Store(false)
	a.bot.await(t, 40*time.Second)
	a.waitStatus(t, site.ID, "up", 2*time.Second)
	if a.countIncidents(t, site.ID, "resolved") != 1 {
		t.Fatal("recovery did not resolve the incident")
	}
	texts, _ := a.bot.snapshot()
	if len(texts) != 2 || !strings.Contains(strings.ToLower(texts[1]), "duration") {
		t.Fatalf("unexpected Telegram open and recovery messages: %q", texts)
	}
}

func TestS2_A2_ConfirmRetryAfterTimeout(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	target := siteTarget(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	a := siteAcceptance(t, true)
	site := a.add(t, target, nil)
	a.waitStatus(t, site.ID, "up", 45*time.Second)
	var page struct {
		Items []struct {
			Trigger, Error string
			OK             bool
		}
	}
	a.h.Do(a.admin, "GET", a.base+"/sites/"+site.ID+"/checks", nil).Want(t, 200, "").Decode(t, &page)
	if len(page.Items) != 2 || page.Items[0].Trigger != "retry" || !page.Items[0].OK ||
		page.Items[1].Trigger != "scheduled" || page.Items[1].OK || page.Items[1].Error != "timeout" {
		t.Fatalf("scheduled timeout and retry: %+v", page.Items)
	}
	if a.countIncidents(t, site.ID, "") != 0 {
		t.Fatal("one failure opened an incident")
	}
	a.bot.quiet(t, time.Second)
}

func TestS2_A3_KeywordMissing(t *testing.T) {
	t.Parallel()
	target := siteTarget(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Fixture response")) })
	a := siteAcceptance(t, true)
	site := a.add(t, target, map[string]any{"keyword": "Welcome"})
	got := a.waitStatus(t, site.ID, "down", 47*time.Second)
	if got.LastError != "keyword missing" || a.countIncidents(t, site.ID, "open") != 1 {
		t.Fatalf("keyword failure = %+v", got)
	}
	a.bot.await(t, 10*time.Second)
}

func TestS2_A6_PrivatePolicyChanges(t *testing.T) {
	t.Parallel()
	target := siteTarget(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	a := siteAcceptance(t, false)
	a.h.Do(a.admin, "POST", a.base+"/sites", map[string]string{"url": "http://192.168.1.10/"}).Want(t, 400, "validation")
	site := a.add(t, target, nil)
	got := a.waitStatus(t, site.ID, "down", 47*time.Second)
	if got.LastError != "egress: address not allowed" {
		t.Fatalf("guard error = %q", got.LastError)
	}
	a.allowPrivate(t)
	a.waitStatus(t, site.ID, "up", 40*time.Second)
}

func TestS2_A7_S2_5_ResultsSurviveCrash(t *testing.T) {
	t.Parallel()
	target := siteTarget(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/down") {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	a := siteAcceptance(t, true)
	var items []monitor
	for i := range 5 {
		path := "/up"
		if i < 2 {
			path = "/down"
		}
		items = append(items, a.add(t, target+path+fmt.Sprint(i), nil))
	}
	if err := clock.Real().Sleep(t.Context(), 3*time.Minute); err != nil {
		t.Fatal(err)
	}
	killed := clock.Real().Now()
	a.h.Kill()
	completions := readSiteCompletions(a.h)
	a.h.StartReady(5 * time.Second)
	dbQuery(t, a.h.Dir, func(ctx context.Context, q db.Querier) error {
		for id, checks := range completions {
			for _, check := range checks {
				if check.CompletedAt.After(killed.Add(-2 * time.Second)) {
					continue
				}
				var exists bool
				if err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM site_checks WHERE site_id=? AND ts_ms=?)", id, check.StartMS).Scan(&exists); err != nil {
					return err
				}
				if !exists {
					return fmt.Errorf("missing committed observation for %s at %d", id, check.StartMS)
				}
			}
		}
		for i, site := range items {
			if len(completions[site.ID]) < 2 {
				return fmt.Errorf("too few observations for %s", site.ID)
			}
			var status string
			var incidentCount, failures int
			row := q.QueryRowContext(ctx, `SELECT st.status,
 (SELECT COUNT(*) FROM incidents i WHERE i.source_type='site' AND i.source_id=st.site_id
  AND i.kind='site_down' AND i.state='open'),
 (SELECT COUNT(*) FROM site_checks c WHERE c.site_id=st.site_id AND c.trigger<3 AND c.ok=0)
 FROM site_state st WHERE st.site_id=?`, site.ID)
			if err := row.Scan(&status, &incidentCount, &failures); err != nil {
				return err
			}
			want, incidents := "up", 0
			if i < 2 {
				want, incidents = "down", 1
				if failures < 2 {
					return fmt.Errorf("too few counted failures for %s", site.ID)
				}
			}
			if status != want || incidentCount != incidents {
				return fmt.Errorf("site %s after crash: %s with %d open incidents", site.ID, status, incidentCount)
			}
		}
		return nil
	})
	deadline := clock.Real().Now().Add(32 * time.Second)
	for {
		seen := 0
		for _, item := range items {
			var state struct {
				LastCheck *int64 `json:"last_check_ms"`
			}
			a.h.Do(a.admin, "GET", a.base+"/sites/"+item.ID, nil).Want(t, 200, "").Decode(t, &state)
			if state.LastCheck != nil && *state.LastCheck >= killed.UnixMilli() {
				seen++
			}
		}
		if seen == len(items) {
			return
		}
		if !clock.Real().Now().Before(deadline) {
			t.Fatalf("only %d sites resumed after restart", seen)
		}
		if err := clock.Real().Sleep(t.Context(), 300*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
}

type checkCompletion struct {
	Message     string    `json:"msg"`
	ID          string    `json:"id"`
	StartMS     int64     `json:"ts_ms"`
	CompletedAt time.Time `json:"time"`
}

func readSiteCompletions(h *hubtest.Hub) map[string][]checkCompletion {
	results := make(map[string][]checkCompletion)
	for line := range strings.SplitSeq(h.Logs(), "\n") {
		var event checkCompletion
		if json.Unmarshal([]byte(line), &event) == nil && event.Message == "check done" {
			results[event.ID] = append(results[event.ID], event)
		}
	}
	return results
}

func siteTarget(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	_, port, err := net.SplitHostPort(s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return "http://" + net.JoinHostPort(sitesHost, port)
}

type sitesAcceptance struct {
	alertHub
	workspace string
}

func siteAcceptance(t *testing.T, private bool) sitesAcceptance {
	t.Helper()
	bot := newBotAPI(t)
	netTarget := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(netTarget.Close)
	h := hubtest.New(t, "watchet-sitestest")
	h.Env = append(h.Env, "WATCHET_TELEGRAM_API_URL="+bot.server.URL, "WATCHET_TEST_EGRESS_LOOPBACK=1",
		"WATCHET_TEST_HOSTS="+sitesHost+"=127.0.0.1", "WATCHET_LOG_LEVEL=debug")
	h.StartReady(5 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	h.Do(admin, "PATCH", api+"/settings", map[string]string{"netcheck_targets": strings.TrimPrefix(netTarget.URL, "http://")}).Want(t, 200, "")
	ws := createWorkspace(h, admin, "sites")
	h.Do(admin, "POST", api+"/w/"+ws.Slug+"/members/self", map[string]string{"role": "developer"},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "member.self", ws.ID)).Want(t, 200, "")
	a := sitesAcceptance{alertHub: alertHub{h: h, admin: admin, bot: bot, base: api + "/w/" + ws.Slug}, workspace: ws.ID}
	h.Do(admin, "POST", a.base+"/channels", map[string]any{"name": "Ops", "type": "telegram", "config": map[string]any{
		"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZacceptance", "chat_id": -1001,
	}}).Want(t, 201, "")
	if private {
		a.allowPrivate(t)
	}
	return a
}

func (a sitesAcceptance) allowPrivate(t *testing.T) {
	t.Helper()
	a.h.Do(a.admin, "PATCH", api+"/workspaces/"+a.workspace+"/limits", map[string]bool{"allow_private_targets": true},
		"X-Watchet-Confirm", a.h.Confirm(a.admin, hubtest.Password, "workspace.limits", a.workspace)).Want(t, 200, "")
}

func (a sitesAcceptance) add(t *testing.T, target string, fields map[string]any) monitor {
	t.Helper()
	if fields == nil {
		fields = map[string]any{}
	}
	fields["url"], fields["interval_s"], fields["timeout_ms"] = target, 30, 1000
	var site monitor
	a.h.Do(a.admin, "POST", a.base+"/sites", fields).Want(t, 201, "").Decode(t, &site)
	return site
}

func (a sitesAcceptance) waitStatus(t *testing.T, id, want string, timeout time.Duration) monitor {
	t.Helper()
	deadline := clock.Real().Now().Add(timeout)
	for {
		var site monitor
		a.h.Do(a.admin, "GET", a.base+"/sites/"+id, nil).Want(t, 200, "").Decode(t, &site)
		if site.Status == want {
			return site
		}
		if !clock.Real().Now().Before(deadline) {
			t.Fatalf("site %s: status %s, want %s", site.ID, site.Status, want)
		}
		if err := clock.Real().Sleep(t.Context(), 300*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
}

func (a sitesAcceptance) countIncidents(t *testing.T, id, state string) int {
	t.Helper()
	var page struct {
		Items []struct{ State string }
	}
	a.h.Do(a.admin, "GET", a.base+"/incidents?source_type=site&source_id="+id, nil).Want(t, 200, "").Decode(t, &page)
	count := 0
	for _, item := range page.Items {
		if state == "" || item.State == state {
			count++
		}
	}
	return count
}

func TestS2_SCH_7_TerminationFlushesCompletedCheck(t *testing.T) {
	t.Parallel()
	blocked, ready := make(chan struct{}, 1), make(chan struct{}, 1)
	release := make(chan struct{})
	target := siteTarget(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/blocked" {
			blocked <- struct{}{}
			<-r.Context().Done()
			return
		}
		ready <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	a := siteAcceptance(t, true)
	create := func(path string) monitor {
		t.Helper()
		var site monitor
		a.h.Do(a.admin, "POST", a.base+"/sites", map[string]any{
			"url": target + path, "interval_s": 60, "timeout_ms": 50000,
		}).Want(t, 201, "").Decode(t, &site)
		return site
	}
	hung, completed := create("/blocked"), create("/ready")
	ctx, cancel := clock.WithTimeout(t.Context(), clock.Real(), 35*time.Second)
	defer cancel()
	for _, began := range []chan struct{}{blocked, ready} {
		select {
		case <-began:
		case <-ctx.Done():
			t.Fatal("the two probes did not start")
		}
	}
	close(release)
	for len(readSiteCompletions(a.h)[completed.ID]) == 0 {
		if err := clock.Real().Sleep(ctx, 20*time.Millisecond); err != nil {
			t.Fatal("successful probe did not finish")
		}
	}
	// The debug line is emitted just before enqueueing. Give the writer time to accept the observation.
	if err := clock.Real().Sleep(ctx, 60*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	a.h.Stop()
	dbQuery(t, a.h.Dir, func(ctx context.Context, q db.Querier) error {
		rows, err := q.QueryContext(ctx, "SELECT site_id FROM site_checks WHERE site_id IN (?,?)", completed.ID, hung.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		if len(ids) != 1 || ids[0] != completed.ID {
			return fmt.Errorf("unexpected persisted probes after SIGTERM: %v", ids)
		}
		return rows.Err()
	})
}
