package api_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS2_API_1_S2_API_7_S2_API_8_S2_API_9_S2_API_10_S2_API_11_S2_DSH_1_S2_DSH_2_Reads(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	const root = "/api/watchet/w/ws/"
	create := func(name string) string {
		t.Helper()
		r := client.Do("POST", root+"sites", map[string]string{"name": name, "url": "https://localhost/"})
		expect(t, r, 201, "")
		var item siteView
		r.Decode(&item)
		return item.ID
	}
	a, b := create("alpha"), create("beta")
	h.Exec(t, "UPDATE site_state SET status='down' WHERE site_id=?", b)
	now := h.Clock().Now().UnixMilli()
	h.Exec(t, "INSERT INTO site_checks (site_id,ts_ms,trigger,interval_s,ok,latency_ms) VALUES (?,?,0,60,1,17)", a, now-1000)
	r := client.Do("GET", root+"sites?sort=status&limit=1", nil)
	expect(t, r, 200, "")
	var page struct {
		Items      []siteView
		NextCursor string `json:"next_cursor"`
	}
	r.Decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != b || page.NextCursor == "" ||
		strings.Contains(string(r.Body()), "\"headers\"") || strings.Contains(string(r.Body()), "\"body\"") {
		t.Fatalf("site page = %s", r.Body())
	}
	for _, path := range []string{
		"sites?status=unknown&q=ALPHA", "sites/" + a, "sites/" + a + "/checks?limit=200",
		"sites/" + a + "/uptime?days=1", "sites/" + a + "/latency?range=1h", "sites/" + a + "/latency?range=7d",
		"sites/" + a + "/latency?range=30d", "sites/sparklines?ids=" + a + "," + b, "ssl?state=pending",
	} {
		t.Run(path, func(t *testing.T) { expect(t, client.Do("GET", root+path, nil), 200, "") })
	}
	expect(t, client.Do("GET", root+"sites/"+a+"/latency?range=2h", nil), 400, "bad_request")
	expect(t, client.Do("GET", root+"sites/sparklines?ids=missing", nil), 404, "not_found")
	r = client.Do("GET", root+"dashboard/summary", nil)
	expect(t, r, 200, "")
	var summary struct {
		Sites struct {
			Total, Down, Unknown int
			Rows                 []siteView
		}
		SSL map[string]int
	}
	r.Decode(&summary)
	if summary.Sites.Total != 2 || summary.Sites.Down != 1 || summary.Sites.Unknown != 1 ||
		len(summary.Sites.Rows) != 2 || summary.Sites.Rows[0].ID != b ||
		!reflect.DeepEqual(summary.SSL, map[string]int{"total": 1, "pending": 1, "ok": 0, "expiring": 0, "expired": 0, "invalid": 0, "error": 0}) {
		t.Fatalf("dashboard = %s", r.Body())
	}
}

func TestS2_API_5_S2_API_6_S2_RUN_6_PauseAndDraftValidation(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	const root = "/api/watchet/w/ws/"
	r := client.Do("POST", root+"sites", map[string]string{"url": "http://localhost/"})
	expect(t, r, 201, "")
	var site siteView
	r.Decode(&site)
	expect(t, client.Do("POST", root+"sites/"+site.ID+"/pause", nil), 200, "")
	expect(t, client.Do("POST", root+"sites/"+site.ID+"/check-now", nil), 409, "site_paused")
	expect(t, client.Do("POST", root+"sites/test", map[string]string{"site_id": "unknown"}), 404, "not_found")
	for range 9 {
		expect(t, client.Do("POST", root+"sites/test", map[string]string{"url": "invalid"}), 400, "validation")
	}
	r = client.Do("POST", root+"sites/test", map[string]string{"url": "invalid"})
	expect(t, r, 429, "rate_limited")
	if len(h.Read(t, "SELECT id FROM sites")) != 1 || len(h.Read(t, "SELECT ts_ms FROM site_checks")) != 0 {
		t.Fatal("draft made a database change")
	}
}

func TestS2_API_20_BodyOnlyForManagers(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	f := h.Seed()
	base := "/api/watchet/w/" + f.W.Slug + "/sites"
	const secret = "password=canary"
	r := f.Dev.Do("POST", base, map[string]string{"url": "http://localhost/login", "method": "POST", "body": secret})
	expect(t, r, 201, "")
	var site struct{ ID string }
	r.Decode(&site)
	var got struct{ Body *string }
	r = f.Dev.Do("GET", base+"/"+site.ID, nil)
	expect(t, r, 200, "")
	if r.Decode(&got); got.Body == nil || *got.Body != secret {
		t.Fatalf("the body for a manager: %s", r.Body())
	}
	r = f.Obs.Do("GET", base+"/"+site.ID, nil)
	expect(t, r, 200, "")
	if strings.Contains(string(r.Body()), "canary") || !strings.Contains(string(r.Body()), `"body":null`) {
		t.Fatalf("an observer reads the body: %s", r.Body())
	}
}
