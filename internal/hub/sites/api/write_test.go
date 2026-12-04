package api_test

import (
	"context"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/sites/api"
)

type writesModule struct{}

func (writesModule) Name() string { return "sites_write_fixture" }

func (writesModule) Register(a *app.App, r *httpx.Router) error {
	return (api.Routes{DB: a.DB, Access: a.Access, Sites: a.Sites, Quota: a.Quota}).RegisterWrites(r)
}
func (writesModule) Start(context.Context) error { return nil }
func (writesModule) Stop(context.Context) error  { return nil }

func expect(t *testing.T, r *apptest.Response, status int, code string) {
	t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		t.Fatalf("response %d %s, want %d %s", r.Status(), r.Code(), status, code)
	}
}

type siteView struct {
	ID          string            `json:"id"`
	Headers     map[string]string `json:"headers"`
	SSLTargetID *string           `json:"ssl_target_id"`
	Status      string            `json:"status"`
}

func TestS2_API_2_S2_API_3_S2_API_4_S2_API_17_S2_API_18_S2_REV_1_SiteWrites(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(writesModule{}))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	const path = "/api/watchet/w/ws/sites"
	const canary = "fixture-site-header-canary"
	r := client.Do("POST", path, map[string]any{
		"url": "https://example.test/?probe=fixture-query", "headers": map[string]string{"X-A": canary, "X-B": "remove"},
	})
	expect(t, r, 201, "")
	var view siteView
	r.Decode(&view)
	if view.ID == "" || view.SSLTargetID == nil || view.Headers["X-A"] != "••••" || strings.Contains(string(r.Body()), canary) {
		t.Fatal("missing site, TLS link or masked header")
	}
	id := view.ID
	item := path + "/" + id
	expect(t, client.Do("PATCH", item, map[string]any{"paused": true}), 400, "bad_request")
	expect(t, client.Do("PATCH", item, map[string]any{"headers": map[string]string{"X-Unknown": "••••"}}), 400, "validation")
	r = client.Do("PATCH", item, map[string]any{"headers": map[string]string{"x-a": "••••", "X-C": "fresh"}})
	expect(t, r, 200, "")
	view.Headers = nil
	r.Decode(&view)
	if len(view.Headers) != 2 || view.Headers["X-B"] != "" || view.Headers["X-A"] != "••••" || view.Headers["X-C"] != "••••" {
		t.Fatal("header merge did not preserve, add and remove as requested")
	}
	for _, action := range []string{"pause", "pause", "resume", "resume"} {
		expect(t, client.Do("POST", item+"/"+action, nil), 200, "")
	}
	row := h.Read(t, "SELECT config_rev,headers FROM sites WHERE id=?", id)[0]
	if row["config_rev"] != int64(4) || !strings.HasPrefix(row["headers"].(string), "v1:") || strings.Contains(row["headers"].(string), canary) {
		t.Fatal("wrong revision or unsealed header data")
	}
	audits := h.Read(t, "SELECT action,meta FROM audit_log WHERE target_id=? ORDER BY id", id)
	if len(audits) != 4 {
		t.Fatalf("audit count %d", len(audits))
	}
	for _, audit := range audits {
		meta := audit["meta"].(string)
		if strings.Contains(meta, canary) || strings.Contains(meta, "fixture-query") {
			t.Fatal("audit exposed request configuration")
		}
	}
	if strings.Contains(h.Logs(), canary) {
		t.Fatal("logs contain header canary")
	}
}

func TestS2_LNK_1_S2_LNK_2_S2_LNK_3_S2_API_12_S2_API_13_S2_API_14_S2_MNT_4_TargetLinks(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(writesModule{}))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	const path = "/api/watchet/w/ws/"
	r := client.Do("POST", path+"ssl", map[string]any{"host": "EXAMPLE.test."})
	expect(t, r, 201, "")
	var target struct{ ID string }
	r.Decode(&target)
	expect(t, client.Do("POST", path+"ssl", map[string]any{"host": "example.test"}), 409, "ssl_target_exists")
	r = client.Do("POST", path+"sites", map[string]string{"url": "https://example.test/"})
	expect(t, r, 201, "")
	var view siteView
	r.Decode(&view)
	if view.SSLTargetID == nil || *view.SSLTargetID != target.ID {
		t.Fatal("site did not reuse the user-created target")
	}
	expect(t, client.Do("DELETE", path+"ssl/"+target.ID, nil), 409, "ssl_target_linked")
	expect(t, client.Do("PATCH", path+"ssl/"+target.ID, map[string]bool{"enabled": false}), 200, "")
	expect(t, client.Do("POST", path+"sites/"+view.ID+"/pause", nil), 200, "")
	r = client.Do("PATCH", path+"sites/"+view.ID, map[string]string{"url": "https://other.test/"})
	expect(t, r, 200, "")
	r.Decode(&view)
	if view.SSLTargetID == nil || *view.SSLTargetID == target.ID {
		t.Fatal("site did not relink")
	}
	auto := *view.SSLTargetID
	expect(t, client.Do("DELETE", path+"sites/"+view.ID, nil), 204, "")
	rows := h.Read(t, "SELECT id FROM ssl_targets WHERE id IN (?,?)", auto, target.ID)
	if len(rows) != 1 || rows[0]["id"] != target.ID {
		t.Fatal("unlink did not retain only the standalone target")
	}
	expect(t, client.Do("DELETE", path+"ssl/"+target.ID, nil), 204, "")
}

func TestS2_API_16_SiteWriteScope(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(writesModule{}))
	seed := h.Seed()
	r := seed.Dev.Do("POST", "/api/watchet/w/"+seed.W.Slug+"/sites", map[string]string{"url": "http://example.test/"})
	expect(t, r, 201, "")
	var view siteView
	r.Decode(&view)
	path := "/api/watchet/w/" + seed.W2.Slug + "/sites/"
	for _, id := range []string{view.ID, "missing"} {
		expect(t, seed.Other.Do("PATCH", path+id, map[string]string{"name": "New"}), 404, "not_found")
	}
}

func TestS2_API_2_S2_API_12_Quota(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(writesModule{}))
	seed := h.Seed()
	limits := "/api/watchet/workspaces/" + seed.W.ID + "/limits"
	expect(t, seed.Adm.Do("PATCH", limits, map[string]any{"limits": map[string]int{"sites": 1, "ssl_targets": 1}},
		apptest.Confirm("workspace.limits", seed.W.ID)), 200, "")
	path := "/api/watchet/w/" + seed.W.Slug + "/"
	expect(t, seed.Dev.Do("POST", path+"sites", map[string]string{"url": "https://example.test/"}), 201, "")
	expect(t, seed.Dev.Do("POST", path+"sites", map[string]string{"url": "https://example.test/"}), 409, "quota_exceeded")
	expect(t, seed.Dev.Do("POST", path+"ssl", map[string]string{"host": "first.test"}), 201, "")
	expect(t, seed.Dev.Do("POST", path+"ssl", map[string]string{"host": "second.test"}), 409, "quota_exceeded")
}
