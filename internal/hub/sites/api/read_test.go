package api_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS2_API_1_S2_DSH_1_S2_DSH_2_Reads(t *testing.T) {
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

// TestS2_API_7_S2_API_8_S2_API_9_S2_API_10_S2_API_11_ReadValues seeds two sites that differ in every figure.
func TestS2_API_7_S2_API_8_S2_API_9_S2_API_10_S2_API_11_ReadValues(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	const root = "/api/watchet/w/ws/"
	get := func(path string, into any) {
		t.Helper()
		r := client.Do("GET", root+path, nil)
		expect(t, r, 200, "")
		r.Decode(into)
	}
	now := h.Clock().Now()
	hour, old := now.Truncate(time.Hour), now.AddDate(0, 0, -3).UnixMilli()
	ids := make(map[string]string)
	for name, status := range map[string]string{"alpha": "up", "beta": "down"} {
		var item siteView
		r := client.Do("POST", root+"sites", map[string]string{"name": name, "url": "https://localhost/"})
		expect(t, r, 201, "")
		r.Decode(&item)
		ids[name] = item.ID
		h.Exec(t, "UPDATE sites SET created=? WHERE id=?", old, item.ID)
		h.Exec(t, "UPDATE site_state SET status=? WHERE site_id=?", status, item.ID)
		h.Exec(t, "DELETE FROM site_status_log WHERE site_id=?", item.ID)
		h.Exec(t, "INSERT INTO site_status_log (site_id,ts_ms,status) VALUES (?,?,?)", item.ID, old, status)
	}
	at := func(minutes int) int64 { return hour.Add(time.Duration(minutes) * time.Minute).UnixMilli() }
	check := func(name string, minutes, trigger, latency int, failure string) {
		t.Helper()
		h.Exec(t, "INSERT INTO site_checks (site_id,ts_ms,trigger,interval_s,ok,latency_ms,error) VALUES (?,?,?,60,?,?,?)",
			ids[name], at(minutes), trigger, failure == "", latency, failure)
	}
	check("alpha", -80, 0, 40, "")
	check("alpha", -30, 0, 10, "")
	check("alpha", -29, 0, 20, "timeout")
	check("alpha", -28, 3, 900, "hub offline")
	check("beta", -30, 0, 70, "status 500")

	var checks struct {
		Items []struct {
			TSMS      int64 `json:"ts_ms"`
			Trigger   string
			OK        bool
			LatencyMS int64 `json:"latency_ms"`
			Error     string
		}
		NextCursor string `json:"next_cursor"`
	}
	get("sites/"+ids["alpha"]+"/checks?limit=3", &checks)
	if c := checks.Items; len(c) != 3 || checks.NextCursor == "" || c[0].TSMS != at(-28) || c[0].Error != "hub offline" ||
		c[1].TSMS != at(-29) || c[1].Trigger != "scheduled" || c[1].OK || c[1].LatencyMS != 20 || c[2].TSMS != at(-30) || !c[2].OK {
		t.Errorf("checks = %+v", checks)
	}
	get("sites/"+ids["alpha"]+"/checks?limit=3&cursor="+checks.NextCursor, &checks)
	if len(checks.Items) != 1 || checks.Items[0].TSMS != at(-80) {
		t.Errorf("second page = %+v", checks.Items)
	}

	yesterday, today := hour.Add(-time.Hour).Format(time.DateOnly), now.Format(time.DateOnly)
	for name, want := range map[string]float64{"alpha": 1, "beta": 0} {
		var uptime struct {
			Days []struct {
				Day string
				Pct *float64
			}
		}
		get("sites/"+ids[name]+"/uptime?days=2", &uptime)
		if d := uptime.Days; len(d) != 2 || d[0].Day != yesterday || d[1].Day != today || d[0].Pct == nil || *d[0].Pct != want {
			t.Errorf("uptime of %s = %+v, want %v yesterday", name, d, want)
		}
	}

	type series struct {
		TSMS []int64 `json:"ts_ms"`
		MS   []int64
	}
	for name, want := range map[string]struct{ down, points int }{"alpha": {0, 2}, "beta": {1, 1}} {
		var latency struct {
			series
			StepS int `json:"step_s"`
			Down  []struct {
				FromMS int64 `json:"from_ms"`
				ToMS   int64 `json:"to_ms"`
			}
		}
		get("sites/"+ids[name]+"/latency?range=1h", &latency)
		if latency.StepS != 0 || len(latency.Down) != want.down || len(latency.MS) != want.points || latency.TSMS[0] != at(-30) {
			t.Errorf("latency of %s = %+v", name, latency)
		}
		if name == "alpha" && !slices.Equal(latency.MS, []int64{10, 20}) {
			t.Errorf("latency of alpha = %v", latency.MS)
		}
		if name == "beta" && latency.Down[0].ToMS-latency.Down[0].FromMS != time.Hour.Milliseconds() {
			t.Errorf("down for the whole range = %+v", latency.Down)
		}
	}

	sparklines := make(map[string]series)
	get("sites/sparklines?hours=3&ids="+ids["alpha"]+","+ids["beta"], &sparklines)
	if a, b := sparklines[ids["alpha"]], sparklines[ids["beta"]]; !slices.Equal(a.MS, []int64{40, 15}) ||
		!slices.Equal(a.TSMS, []int64{at(-120), at(-60)}) || !slices.Equal(b.MS, []int64{70}) {
		t.Errorf("sparklines = %+v", sparklines)
	}

	for host, days := range map[string]int{"late.test": 60, "soon.test": 40} {
		h.Exec(t, `INSERT INTO ssl_targets (id,workspace_id,host,port,auto_created,last_checked_ms,last_ok_ms,not_after_ms,chain_valid,hostname_ok,created,updated)
 SELECT ?,id,?,443,0,?,?,?,1,1,1,1 FROM workspaces WHERE slug='ws'`, host, host, old, old, now.AddDate(0, 0, days).UnixMilli())
	}
	for query, want := range map[string][]string{"": {"soon.test", "late.test", "localhost"}, "?state=pending": {"localhost"}, "?state=ok": {"soon.test", "late.test"}} {
		var targets struct{ Items []struct{ Host string } }
		get("ssl"+query, &targets)
		var hosts []string
		for _, item := range targets.Items {
			hosts = append(hosts, item.Host)
		}
		if !slices.Equal(hosts, want) {
			t.Errorf("ssl%s = %v, want %v", query, hosts, want)
		}
	}
	var found struct{ Items []siteView }
	if get("sites?status=up&q=ALPHA", &found); len(found.Items) != 1 || found.Items[0].ID != ids["alpha"] {
		t.Errorf("filtered sites = %+v", found.Items)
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
