//go:build egresstest

package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// answered runs a request that waits for a check and moves the clock until its answer is there.
func (f fixture) answered(t *testing.T, method, path string, body any) *apptest.Response {
	t.Helper()
	out := make(chan *apptest.Response, 1)
	go func() { out <- f.seed.Dev.Do(method, path, body) }()
	var response *apptest.Response
	f.advance(t, 12, func() bool {
		select {
		case response = <-out:
			return true
		default:
			return false
		}
	})
	if response == nil {
		t.Fatalf("%s %s did not answer", method, path)
	}
	return response
}

func TestS23_SEC_1_S23_RUN_1_S23_ERR_1_ReceivedValueStaysOut(t *testing.T) {
	f := scenario(t, apptest.WithTelegram(), apptest.WithEnv(map[string]string{"WATCHET_LOG_LEVEL": "debug"}))
	f.telegramChannel(t)
	const received = "received-fixture-canary"
	target := f.h.SiteHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Fixture", received)
		_, _ = w.Write([]byte(`{"state":"` + received + `"}`))
	}))
	condition := func(source, name, op, value string) map[string]any {
		return map[string]any{"source": source, "name": name, "op": op, "value": value}
	}
	config := map[string]any{
		"url": target, "interval_s": 86400, "fail_threshold": 1,
		"conditions": []any{condition("header", "X-Fixture", "exists", ""), condition("json", "state", "equals", "ready")},
	}
	const reason = "condition 2 not met: json state equals"
	draft := f.answered(t, "POST", f.root+"/test", config)
	expect(t, draft, 200, "")
	var tested checkView
	draft.Decode(&tested)
	if tested.OK || tested.Error != reason {
		t.Fatalf("draft test = %+v", tested)
	}
	created := f.seed.Dev.Do("POST", f.root, config)
	expect(t, created, 201, "")
	var site siteView
	created.Decode(&site)
	f.advance(t, 30, func() bool {
		return len(f.h.Read(t, `SELECT 1 FROM notifications_log n JOIN incidents i ON i.id=n.incident_id
 WHERE i.source_id=? AND i.kind='site_down' AND n.state='sent'`, site.ID)) == 1
	})
	if got := f.lastError(t, site.ID); got != reason || f.status(t, site.ID) != "down" {
		t.Fatalf("status = %s, error = %q", f.status(t, site.ID), got)
	}
	places := map[string]string{
		"draft test": string(draft.Body()),
		"log":        f.h.Logs(),
		"messages":   fmt.Sprint(f.h.Telegram().Messages()),
		"check list": string(f.seed.Dev.Do("GET", f.root+"/"+site.ID+"/checks", nil).Body()),
	}
	for _, table := range []string{"site_checks", "site_state", "incidents", "notifications_log", "audit_log"} {
		places[table] = fmt.Sprint(f.h.Read(t, "SELECT * FROM "+table))
	}
	for place, text := range places {
		if strings.Contains(text, received) {
			t.Errorf("the received value is in %s", place)
		}
	}
	// The interval is a day, so only a check at once can bring the site up.
	expect(t, f.spaced("PATCH", f.root+"/"+site.ID, map[string]any{
		"conditions": []any{condition("json", "state", "not_equals", "ready")},
	}), 200, "")
	f.advance(t, 30, func() bool { return f.status(t, site.ID) == "up" })
	if got := f.status(t, site.ID); got != "up" {
		t.Fatalf("status after the change = %s", got)
	}
}

func TestS23_WRN_3_OwnDaysOpenAndCloseTheAlertAtOnce(t *testing.T) {
	f := scenario(t)
	now := f.h.Clock().Now()
	origin := f.h.SiteTLS(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), now.Add(-time.Hour), now.Add(20*24*time.Hour), apptest.SiteHost)
	id := f.addCertificate(t, origin)
	path := strings.TrimSuffix(f.root, "/sites") + "/ssl/" + id
	alerts := func(state string) int {
		return len(f.h.Read(t, "SELECT 1 FROM incidents WHERE source_id=? AND kind='ssl_expiry' AND state=?", id, state))
	}
	if state := f.checkCertificate(t, id); state != "ok" || alerts("open") != 0 {
		t.Fatalf("20 days left under the common threshold: %s, %d open", state, alerts("open"))
	}
	expect(t, f.spaced("PATCH", path, map[string]any{"warn_days": 30}), 200, "")
	f.advance(t, 30, func() bool { return alerts("open") == 1 })
	if alerts("open") != 1 {
		t.Fatal("30 days of its own opened no alert")
	}
	expect(t, f.spaced("PATCH", path, map[string]any{"warn_days": nil}), 200, "")
	f.advance(t, 30, func() bool { return alerts("open") == 0 })
	if alerts("open") != 0 || alerts("resolved") != 1 {
		t.Fatalf("back to the common threshold: %d open, %d resolved", alerts("open"), alerts("resolved"))
	}
}
