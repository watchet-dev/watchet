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

func TestS2_A7_S2_5_ResultsSurviveCrash(t *testing.T) {
	t.Parallel()
	target := siteTarget(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/down") {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	a := siteAcceptance(t)
	var items []monitor
	for i := range 5 {
		path := "/up"
		if i < 2 {
			path = "/down"
		}
		items = append(items, a.add(t, target+path+fmt.Sprint(i), nil))
	}
	// Kill once every site has two completed checks: enough to prove both the stored rows and the state they imply.
	deadline := clock.Real().Now().Add(2 * time.Minute)
	for {
		completions := readSiteCompletions(a.h)
		done := 0
		for _, site := range items {
			if len(completions[site.ID]) >= 2 {
				done++
			}
		}
		if done == len(items) {
			break
		}
		if !clock.Real().Now().Before(deadline) {
			t.Fatalf("only %d of %d sites completed two checks", done, len(items))
		}
		if err := clock.Real().Sleep(t.Context(), 300*time.Millisecond); err != nil {
			t.Fatal(err)
		}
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
	deadline = clock.Real().Now().Add(32 * time.Second)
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

func siteAcceptance(t *testing.T) sitesAcceptance {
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
	h.Do(admin, "PATCH", api+"/settings", map[string]string{"netcheck_targets": strings.TrimPrefix(netTarget.URL, "http://")},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "settings.netcheck", "global")).Want(t, 200, "")
	ws := createWorkspace(h, admin, "sites")
	a := sitesAcceptance{alertHub: alertHub{h: h, admin: admin, bot: bot, base: api + "/w/" + ws.Slug}, workspace: ws.ID}
	h.Do(admin, "POST", a.base+"/channels", map[string]any{"name": "Ops", "type": "telegram", "config": map[string]any{
		"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZacceptance", "chat_id": -1001,
	}}).Want(t, 201, "")
	a.allowPrivate(t)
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
	a := siteAcceptance(t)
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
