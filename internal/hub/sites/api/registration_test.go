package api_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type siteRegistration struct{ hub *app.App }

func (*siteRegistration) Name() string                { return "sites_registration_fixture" }
func (*siteRegistration) Start(context.Context) error { return nil }
func (*siteRegistration) Stop(context.Context) error  { return nil }
func (m *siteRegistration) Register(a *app.App, _ *httpx.Router) error {
	m.hub = a
	return nil
}

func TestS2_WIRE_1_S2_ALR_1_S2_ALR_4_FrozenRegistryAndCommittedMute(t *testing.T) {
	module := new(siteRegistration)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true), apptest.WithModules(module))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	a := module.hub
	if a.Sites == nil || a.Sites.Register(a.Quota, a.Health, a.RegisterMetrics) == nil {
		t.Fatal("sites must be installed and frozen")
	}
	previous := ""
	for _, module := range app.Modules() {
		if module.Name() == "sites" && previous != "gateway" {
			t.Fatalf("sites module follows %q", previous)
		}
		previous = module.Name()
	}
	for _, want := range []alerting.KindSpec{
		{Name: "site_down", SourceType: "site", Severity: alerting.Critical, DefaultOn: true},
		{Name: "site_degraded", SourceType: "site", Severity: alerting.Warning},
		{Name: "ssl_expiry", SourceType: "ssl", Severity: alerting.Warning, DefaultOn: true},
		{Name: "ssl_invalid", SourceType: "ssl", Severity: alerting.Critical, DefaultOn: true},
		{Name: "ssl_unreachable", SourceType: "ssl", Severity: alerting.Warning, DefaultOn: true},
	} {
		got, ok := a.Alerting.Kind(want.Name)
		if !ok || got.SourceType != want.SourceType || got.Severity != want.Severity || got.DefaultOn != want.DefaultOn ||
			got.Point || got.HubLevel || got.Mandatory {
			t.Fatalf("kind %s = %+v", want.Name, got)
		}
	}
	var item siteView
	res := client.Do("POST", "/api/watchet/w/ws/sites", map[string]string{"url": "https://localhost"})
	expect(t, res, 201, "")
	res.Decode(&item)
	if item.SSLTargetID == nil {
		t.Fatal("missing automatic certificate target")
	}
	end := h.Clock().Now().Add(time.Hour)
	for source, id := range map[string]string{"site": item.ID, "ssl": *item.SSLTargetID} {
		resolver, ok := a.Alerting.Source(source)
		if !ok {
			t.Fatalf("missing %s resolver", source)
		}
		if err := a.DB.Write(t.Context(), func(tx *db.Tx) error {
			ctx := tx.Context()
			if _, err := tx.ExecContext(ctx, "UPDATE sites SET muted_until_ms=? WHERE id=?", end.UnixMilli(), item.ID); err != nil {
				return err
			}
			muted, err := resolver.MutedUntil(ctx, id)
			if err == nil && !muted.IsZero() {
				err = errors.New("resolver saw uncommitted mute")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		muted, err := resolver.MutedUntil(t.Context(), id)
		if err != nil || !muted.Equal(end) {
			t.Fatalf("%s committed mute: %v, %v", source, muted, err)
		}
		h.Exec(t, "UPDATE sites SET muted_until_ms=NULL WHERE id=?", item.ID)
	}
}

// Muting a site also holds back the alerts of its certificate host; the end of the mute sends both. A pause during
// the mute resolves both, so nothing is left to send.
func TestS1_ENG_12_S2_ALR_3_MutedSiteHoldsItsCertificateAlerts(t *testing.T) {
	module := new(siteRegistration)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true), apptest.WithModules(module))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	a := module.hub
	ws := h.Read(t, "SELECT id FROM workspaces WHERE slug='ws'")[0]["id"].(string)
	h.Exec(t, `INSERT INTO notification_channels (id,workspace_id,name,type,config,created,updated)
 VALUES ('chat',?,'Chat','telegram','',0,0)`, ws)
	const sites = "/api/watchet/w/ws/sites"
	muted := func(address string) siteView {
		t.Helper()
		var site siteView
		r := client.Do("POST", sites, map[string]string{"url": address})
		expect(t, r, 201, "")
		r.Decode(&site)
		end := h.Clock().Now().Add(24 * time.Hour).UnixMilli()
		expect(t, client.Do("PATCH", sites+"/"+site.ID, map[string]any{"muted_until_ms": end}), 200, "")
		if err := a.DB.Write(t.Context(), func(tx *db.Tx) error {
			ctx := tx.Context()
			return errors.Join(
				a.Alerting.Open(ctx, tx, alerting.Event{
					WorkspaceID: ws, SourceType: "site", SourceID: site.ID, SourceName: address, Kind: "site_down",
					Severity: alerting.Critical, Reason: "timeout", URL: "/w/ws/sites/" + site.ID,
				}),
				a.Alerting.Open(ctx, tx, alerting.Event{
					WorkspaceID: ws, SourceType: "ssl", SourceID: *site.SSLTargetID, SourceName: address, Kind: "ssl_expiry",
					Severity: alerting.Warning, Reason: "expires soon", URL: "/w/ws/ssl",
				}))
		}); err != nil {
			t.Fatal(err)
		}
		return site
	}
	messages := func(step string, site siteView, want ...string) {
		t.Helper()
		if err := a.Jobs.RunNow(t.Context(), "alerting_remind"); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, row := range h.Read(t, `SELECT i.kind FROM notifications_log n JOIN incidents i ON i.id=n.incident_id
 WHERE n.event='opened' AND i.source_id IN (?,?) ORDER BY i.kind`, site.ID, *site.SSLTargetID) {
			got = append(got, row["kind"].(string))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: alerts of %v, want %v", step, got, want)
		}
	}
	lifted, paused := muted("https://localhost/lifted"), muted("https://localhost:8443/paused")
	messages("muted", lifted)
	expect(t, client.Do("PATCH", sites+"/"+lifted.ID, map[string]any{"muted_until_ms": nil}), 200, "")
	messages("the mute was lifted", lifted, "site_down", "ssl_expiry")
	expect(t, client.Do("POST", sites+"/"+paused.ID+"/pause", nil), 200, "")
	expect(t, client.Do("PATCH", sites+"/"+paused.ID, map[string]any{"muted_until_ms": nil}), 200, "")
	messages("the site was paused during the mute", paused)
}

func TestS2_SSL_4_LinkingAndDisablingResetUnreachable(t *testing.T) {
	module := new(siteRegistration)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true), apptest.WithModules(module))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	a := module.hub
	ws := h.Read(t, "SELECT id FROM workspaces WHERE slug='ws'")[0]["id"].(string)
	const base = "/api/watchet/w/ws/"
	var target struct{ ID string }
	r := client.Do("POST", base+"ssl", map[string]string{"host": "localhost"})
	expect(t, r, 201, "")
	r.Decode(&target)
	setUnreachable := func() {
		t.Helper()
		if err := a.DB.Write(t.Context(), func(tx *db.Tx) error {
			ctx := tx.Context()
			if _, err := tx.ExecContext(ctx, "UPDATE ssl_targets SET consecutive_conn_fails=2 WHERE id=?", target.ID); err != nil {
				return err
			}
			return a.Alerting.Open(ctx, tx, alerting.Event{
				WorkspaceID: ws, SourceType: "ssl", SourceID: target.ID,
				SourceName: "localhost:443", Kind: "ssl_unreachable", Severity: alerting.Warning, Reason: "connect failed", URL: "/w/ws/ssl",
			})
		}); err != nil {
			t.Fatal(err)
		}
	}
	assertResolved := func(reason string) {
		t.Helper()
		rows := h.Read(t, `SELECT t.consecutive_conn_fails,i.state,i.last_reason FROM ssl_targets t JOIN incidents i
 ON i.source_id=t.id WHERE t.id=? AND i.kind='ssl_unreachable' ORDER BY i.id DESC LIMIT 1`, target.ID)
		if len(rows) != 1 || rows[0]["consecutive_conn_fails"] != int64(0) ||
			rows[0]["state"] != "resolved" || rows[0]["last_reason"] != reason {
			t.Fatalf("target unreachable state = %v, want resolved because %s", rows, reason)
		}
	}
	setUnreachable()
	var site siteView
	r = client.Do("POST", base+"sites", map[string]string{"url": "https://localhost/"})
	expect(t, r, 201, "")
	r.Decode(&site)
	assertResolved("linked")
	expect(t, client.Do("DELETE", base+"sites/"+site.ID, nil), 204, "")
	setUnreachable()
	expect(t, client.Do("PATCH", base+"ssl/"+target.ID, map[string]bool{"enabled": false}), 200, "")
	assertResolved("disabled")
}

func TestS2_LNK_4_S12_CFG_3_PauseCoversCertificateAndDomain(t *testing.T) {
	module := new(siteRegistration)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true), apptest.WithModules(module))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	ws := h.Read(t, "SELECT id FROM workspaces WHERE slug='ws'")[0]["id"].(string)
	const base = "/api/watchet/w/ws/sites"
	add := func(path string) siteView {
		t.Helper()
		var site siteView
		r := client.Do("POST", base, map[string]string{"url": "https://localhost/" + path})
		expect(t, r, 201, "")
		r.Decode(&site)
		return site
	}
	shop, blog := add("shop"), add("blog")
	target := h.Read(t, "SELECT id FROM ssl_targets")[0]["id"].(string)
	open := func() {
		t.Helper()
		if err := module.hub.DB.Write(t.Context(), func(tx *db.Tx) error {
			for _, kind := range []string{"ssl_expiry", "domain_expiry"} {
				if err := module.hub.Alerting.Open(tx.Context(), tx, alerting.Event{
					WorkspaceID: ws, SourceType: "ssl", SourceID: target, SourceName: "localhost:443", Kind: kind,
					Severity: alerting.Warning, Reason: "expires in 10 days (2026-01-11)", URL: "/w/ws/ssl",
				}); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(tx.Context(), "UPDATE ssl_targets SET domain_checked_ms=1 WHERE id=?", target)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	left := func() int {
		return len(h.Read(t, "SELECT 1 FROM incidents WHERE source_type='ssl' AND source_id=? AND state='open'", target))
	}
	open()
	expect(t, client.Do("POST", base+"/"+shop.ID+"/pause", nil), 200, "")
	if n := left(); n != 2 {
		t.Fatalf("%d open incidents while another site uses the host, want 2", n)
	}
	expect(t, client.Do("POST", base+"/"+blog.ID+"/pause", nil), 200, "")
	rows := h.Read(t, "SELECT 1 FROM incidents WHERE source_type='ssl' AND state='resolved' AND last_reason='paused'")
	if n := left(); n != 0 || len(rows) != 2 {
		t.Fatalf("%d open and %d paused incidents after the last pause", n, len(rows))
	}
	if rows := h.Read(t, "SELECT 1 FROM ssl_targets WHERE domain_checked_ms IS NULL"); len(rows) != 1 {
		t.Fatal("the domain is not evaluated anew after a resume")
	}

	expect(t, client.Do("POST", base+"/"+blog.ID+"/resume", nil), 200, "")
	open()
	expect(t, client.Do("DELETE", base+"/"+blog.ID, nil), 204, "")
	if n := left(); n != 0 {
		t.Fatalf("%d open incidents of a host that only a paused site uses", n)
	}
}

func TestS2_API_0_RouteBounds(t *testing.T) {
	module := new(siteRegistration)
	apptest.New(t, apptest.WithModules(module))
	type bounds struct {
		body            int64
		deadline, write time.Duration
	}
	expect := map[string]bounds{
		"POST /sites":                {160 << 10, 0, 0},
		"PATCH /sites/{id}":          {160 << 10, 0, 0},
		"POST /sites/test":           {160 << 10, 70 * time.Second, 75 * time.Second},
		"POST /sites/dns-records":    {64 << 10, 70 * time.Second, 75 * time.Second},
		"POST /sites/{id}/check-now": {64 << 10, 70 * time.Second, 75 * time.Second},
		"POST /ssl/{id}/check-now":   {64 << 10, 20 * time.Second, 0},
	}
	for _, route := range module.hub.Router.Routes() {
		key := strings.Replace(route.Pattern, "/api/watchet/w/{ws}", "", 1)
		want, ok := expect[key]
		if !ok {
			continue
		}
		got := bounds{route.BodyLimit, route.RequestDeadline, route.WriteTimeout}
		if got != want {
			t.Errorf("route %s bounds %+v, want %+v", key, got, want)
		}
		delete(expect, key)
	}
	if len(expect) != 0 {
		t.Fatalf("missing routes: %v", expect)
	}
}
