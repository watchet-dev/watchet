//go:build egresstest

package api_test

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func (f fixture) checkCertificate(t *testing.T, id string) string {
	t.Helper()
	path := strings.TrimSuffix(f.root, "/sites") + "/ssl/" + id + "/check-now"
	out := make(chan *apptest.Response, 1)
	go func() { out <- f.seed.Dev.Do("POST", path, nil) }()
	var response *apptest.Response
	f.advance(t, 12, func() bool {
		select {
		case response = <-out:
			return true
		default:
			return false
		}
	})
	expect(t, response, 200, "")
	var result struct{ State string }
	response.Decode(&result)
	return result.State
}

func (f fixture) addCertificate(t *testing.T, origin string) string {
	t.Helper()
	u, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSuffix(f.root, "/sites") + "/ssl"
	res := f.seed.Dev.Do("POST", path, map[string]any{"host": u.Hostname(), "port": port})
	expect(t, res, 201, "")
	var target struct{ ID string }
	res.Decode(&target)
	return target.ID
}

func TestS2_A4_S2_RUN_4_S2_API_15_CertificateAlerts(t *testing.T) {
	f := scenario(t, apptest.WithTelegram())
	base := strings.TrimSuffix(f.root, "/sites")
	expect(t, f.seed.Dev.Do("POST", base+"/channels", map[string]any{
		"name": "Ops", "type": "telegram", "config": map[string]any{
			"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZacceptance", "chat_id": -1001,
		},
	}), 201, "")
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	now := f.h.Clock().Now()
	expires := now.Add(13*24*time.Hour + time.Hour)
	origin, rotate := f.h.RotatingSiteTLS(ok, now.Add(-30*time.Minute), expires, apptest.SiteHost)
	res := f.seed.Dev.Do("POST", f.root, map[string]any{"url": origin, "interval_s": 86400, "fail_threshold": 10})
	expect(t, res, 201, "")
	var site siteView
	res.Decode(&site)
	if site.SSLTargetID == nil {
		t.Fatal("missing linked target")
	}
	target := *site.SSLTargetID
	f.advance(t, 10, func() bool {
		return len(f.h.Read(t, "SELECT 1 FROM ssl_targets WHERE id=? AND last_ok_ms IS NOT NULL", target)) == 1
	})
	expectEvent := func(id, kind, event string) {
		t.Helper()
		f.advance(t, 30, func() bool {
			return len(f.h.Read(t, `SELECT 1 FROM notifications_log n JOIN incidents i ON i.id=n.incident_id
 WHERE i.source_id=? AND i.kind=? AND n.event=? AND n.state='sent'`, id, kind, event)) == 1
		})
	}
	expectEvent(target, "ssl_expiry", "opened")
	f.h.Clock().Advance(expires.Add(-3 * 24 * time.Hour).Sub(f.h.Clock().Now()))
	if state := f.checkCertificate(t, target); state != "expiring" {
		t.Fatalf("near-expiry target state = %s", state)
	}
	expectEvent(target, "ssl_expiry", "escalated")
	now = f.h.Clock().Now()
	rotate(now.Add(-time.Hour), now.Add(90*24*time.Hour), apptest.SiteHost)
	if state := f.checkCertificate(t, target); state != "ok" {
		t.Fatalf("renewed target state = %s", state)
	}
	expectEvent(target, "ssl_expiry", "resolved")
	if got := len(f.h.Telegram().Requests()); got != 3 {
		t.Fatalf("expiry sent %d messages, want 3", got)
	}
	wrong := f.h.SiteTLS(ok, now.Add(-time.Hour), now.Add(90*24*time.Hour), "wrong.test")
	wrongID := f.addCertificate(t, wrong)
	if state := f.checkCertificate(t, wrongID); state != "invalid" {
		t.Fatalf("wrong-name target state = %s", state)
	}
	expectEvent(wrongID, "ssl_invalid", "opened")

	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	unreachable := "https://" + net.JoinHostPort(apptest.SiteHost, strconv.Itoa(l.Addr().(*net.TCPAddr).Port))
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	unreachableID := f.addCertificate(t, unreachable)
	f.advance(t, 10, func() bool {
		return f.h.Read(t, "SELECT consecutive_conn_fails AS failures FROM ssl_targets WHERE id=?", unreachableID)[0]["failures"] == int64(1)
	})
	f.checkCertificate(t, unreachableID)
	expectEvent(unreachableID, "ssl_unreachable", "opened")
	linked := f.create(t, unreachable)
	if linked.SSLTargetID == nil || *linked.SSLTargetID != unreachableID {
		t.Fatal("site did not reuse the target")
	}
	f.checkCertificate(t, unreachableID)
	f.checkCertificate(t, unreachableID)
	if len(f.h.Read(t, "SELECT 1 FROM incidents WHERE source_id=? AND kind='ssl_unreachable' AND state='open'", unreachableID)) != 0 {
		t.Fatal("linked target opened an unreachable incident")
	}
	expect(t, f.seed.Dev.Do("PATCH", base+"/ssl/"+unreachableID, map[string]bool{"enabled": false}), 200, "")
	expect(t, f.seed.Dev.Do("POST", base+"/ssl/"+unreachableID+"/check-now", nil), 409, "ssl_disabled")
}
