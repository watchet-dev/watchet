//go:build egresstest

package api_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// The Stage 2 check scenarios on the fake clock (L2, owner 2026-12-16): nothing in them needs the real binary, and
// on the real clock they only waited for intervals. Sites use the scenario defaults: interval 30 s, timeout 1 s.

func (f fixture) telegramChannel(t *testing.T) {
	t.Helper()
	expect(t, f.seed.Dev.Do("POST", strings.TrimSuffix(f.root, "/sites")+"/channels", map[string]any{
		"name": "Ops", "type": "telegram", "config": map[string]any{
			"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZacceptance", "chat_id": -1001,
		},
	}), 201, "")
}

func (f fixture) addSite(t *testing.T, url string, fields map[string]any) siteView {
	t.Helper()
	if fields == nil {
		fields = map[string]any{}
	}
	fields["url"], fields["interval_s"], fields["timeout_ms"] = url, 30, 1000
	response := f.seed.Dev.Do("POST", f.root, fields)
	expect(t, response, 201, "")
	var site siteView
	response.Decode(&site)
	return site
}

func (f fixture) incidents(t *testing.T, id, state string) int {
	t.Helper()
	return len(f.h.Read(t, "SELECT 1 FROM incidents WHERE source_type='site' AND source_id=? AND state=?", id, state))
}

func (f fixture) lastError(t *testing.T, id string) string {
	t.Helper()
	var item struct {
		LastError string `json:"last_error"`
	}
	f.seed.Dev.Do("GET", f.root+"/"+id, nil).Decode(&item)
	return item.LastError
}

func TestS2_A1_S2_3_OutageAndRecovery(t *testing.T) {
	f := scenario(t, apptest.WithTelegram())
	f.telegramChannel(t)
	var fail atomic.Bool
	target := f.h.SiteHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	site := f.addSite(t, target, nil)
	f.advance(t, 40, func() bool { return f.status(t, site.ID) == "up" })
	fail.Store(true)
	stopped := f.h.Clock().Now()
	// S2-3: interval + 2 × timeout + 20 s from the moment the target stopped answering. The bound is on fake
	// time, so here a fake second takes 100 ms instead of advance's 10 ms: the probes, the incident and the
	// send take real time (much more under -race), which a faster clock turns into fake seconds.
	bound := 30*time.Second + 2*time.Second + 20*time.Second
	for len(f.h.Telegram().Messages()) == 0 && f.h.Clock().Now().Sub(stopped) <= bound {
		f.h.Clock().Advance(time.Second)
		if err := clock.Real().Sleep(t.Context(), 100*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if took := f.h.Clock().Now().Sub(stopped); len(f.h.Telegram().Messages()) != 1 || took > bound {
		t.Fatalf("%d opened messages %s after the target stopped answering", len(f.h.Telegram().Messages()), took)
	}
	if f.status(t, site.ID) != "down" || f.lastError(t, site.ID) != "status 503" || f.incidents(t, site.ID, "open") != 1 {
		t.Fatalf("outage: status %s, error %q", f.status(t, site.ID), f.lastError(t, site.ID))
	}
	// The hub may still retry a send the Bot API has already seen (see apptest Delivered).
	f.advance(t, 120, func() bool { return f.h.Delivered(t) == 1 })
	fail.Store(false)
	f.advance(t, 40, func() bool { return f.h.Delivered(t) == 2 })
	if f.status(t, site.ID) != "up" || f.incidents(t, site.ID, "resolved") != 1 {
		t.Fatal("recovery did not resolve the incident")
	}
	if texts := f.h.Telegram().Messages(); !strings.Contains(strings.ToLower(texts[1]), "duration") {
		t.Fatalf("recovery message without the duration: %q", texts[1])
	}
}

func TestS2_A2_ConfirmRetryAfterTimeout(t *testing.T) {
	f := scenario(t, apptest.WithTelegram())
	f.telegramChannel(t)
	var hits atomic.Int32
	target := f.h.SiteHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	site := f.addSite(t, target, nil)
	f.advance(t, 45, func() bool { return hits.Load() == 1 })
	// The probe timeout runs on the real clock: hold the fake one meanwhile, so no other check falls due.
	if err := clock.Real().Sleep(t.Context(), 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	f.advance(t, 45, func() bool { return f.status(t, site.ID) == "up" })
	var page struct {
		Items []struct {
			Trigger, Error string
			OK             bool
		}
	}
	f.seed.Dev.Do("GET", f.root+"/"+site.ID+"/checks", nil).Decode(&page)
	if len(page.Items) != 2 || page.Items[0].Trigger != "retry" || !page.Items[0].OK ||
		page.Items[1].Trigger != "scheduled" || page.Items[1].OK || page.Items[1].Error != "timeout" {
		t.Fatalf("scheduled timeout and retry: %+v", page.Items)
	}
	if len(f.h.Read(t, "SELECT 1 FROM incidents WHERE source_id=?", site.ID)) != 0 || len(f.h.Telegram().Messages()) != 0 {
		t.Fatal("one failure opened an incident or sent a message")
	}
}

func TestS2_A3_KeywordMissing(t *testing.T) {
	f := scenario(t, apptest.WithTelegram())
	f.telegramChannel(t)
	target := f.h.SiteHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("Fixture response"))
	}))
	site := f.addSite(t, target, map[string]any{"keyword": "Welcome"})
	f.advance(t, 60, func() bool { return f.status(t, site.ID) == "down" && len(f.h.Telegram().Messages()) == 1 })
	if f.lastError(t, site.ID) != "keyword missing" || f.incidents(t, site.ID, "open") != 1 {
		t.Fatalf("keyword failure: %q", f.lastError(t, site.ID))
	}
}

func TestS2_A6_PrivatePolicyChanges(t *testing.T) {
	f := newScenario(t)
	expect(t, f.seed.Dev.Do("POST", f.root, map[string]string{"url": "http://192.168.1.10/"}), 400, "validation")
	target := f.h.SiteHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	site := f.addSite(t, target, nil)
	f.advance(t, 60, func() bool { return f.status(t, site.ID) == "down" })
	if got := f.lastError(t, site.ID); got != "egress: address not allowed" {
		t.Fatalf("guard error = %q", got)
	}
	f.allowPrivate(t)
	f.advance(t, 40, func() bool { return f.status(t, site.ID) == "up" })
}
