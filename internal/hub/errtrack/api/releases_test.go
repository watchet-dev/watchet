package api_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS24_REL_4_S24_REL_5_ReleaseListAndFilter(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors"
	type project struct {
		ID        string
		IntID     int64  `json:"int_id"`
		PublicKey string `json:"public_key"`
	}
	var shop, blog project
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "Shop"}), 201, "").Decode(&shop)
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "Blog"}), 201, "").Decode(&blog)
	send := func(p project, message, release, environment string) {
		t.Helper()
		expect(t, h.Anon().Do("POST", fmt.Sprintf("/api/%d/store/?sentry_key=%s", p.IntID, p.PublicKey),
			map[string]string{"message": message, "release": release, "environment": environment}), 200, "")
		h.Clock().Advance(time.Second)
	}
	send(shop, "cart", "Shop@1.0", "production")
	send(blog, "post", "blog@7", "production")
	send(shop, "cart", "shop@1.1", "production")
	send(shop, "login", "shop@1.1", "staging")
	send(blog, "post", "shop@1.0_", "production")
	send(shop, "cart", "Shop@1.0", "production")

	releases := func(query string) []string {
		t.Helper()
		var list struct {
			Items []struct {
				Release string
				First   int64 `json:"first_seen_ms"`
				Last    int64 `json:"last_seen_ms"`
			}
		}
		expect(t, s.Obs.Do("GET", base+"/releases"+query, nil), 200, "").Decode(&list)
		names := []string{}
		for _, item := range list.Items {
			if item.First <= 0 || item.Last < item.First {
				t.Fatalf("release %+v", item)
			}
			names = append(names, item.Release)
		}
		return names
	}
	for query, want := range map[string][]string{
		"":                                 {"shop@1.0_", "shop@1.1", "blog@7", "Shop@1.0"},
		"?project=" + shop.ID:              {"shop@1.1", "Shop@1.0"},
		"?q=SHOP%401.0":                    {"shop@1.0_", "Shop@1.0"},
		"?q=_":                             {"shop@1.0_"},
		"?q=none&project=" + shop.ID:       {},
		"?q=blog%407&project=" + shop.ID:   {},
		"?q=shop%401.1&project=" + shop.ID: {"shop@1.1"},
	} {
		if got := releases(query); !slices.Equal(got, want) {
			t.Errorf("releases%s = %v, want %v", query, got, want)
		}
	}
	expect(t, s.Obs.Do("GET", base+"/releases?project=unknown", nil), 404, "not_found")
	expect(t, s.Obs.Do("GET", base+"/releases?q="+strings.Repeat("a", 201), nil), 400, "bad_request")
	expect(t, s.Obs.Do("GET", base+"/releases?q=", nil), 400, "bad_request")

	issues := func(query string) []string {
		t.Helper()
		var list struct{ Items []struct{ Title string } }
		expect(t, s.Obs.Do("GET", base+"/issues?"+query, nil), 200, "").Decode(&list)
		titles := []string{}
		for _, item := range list.Items {
			titles = append(titles, item.Title)
		}
		return titles
	}
	for query, want := range map[string][]string{
		"release=shop%401.1":                              {"cart", "login"},
		"release=shop%401.1&environment=staging":          {"login"},
		"release=shop%401.1&project=" + blog.ID:           {},
		"release=Shop%401.0&project=" + shop.ID + "&q=ca": {"cart"},
		"release=shop%401.0":                              {},
		"release=shop%401.1&limit=1":                      {"cart"},
	} {
		if got := issues(query); !slices.Equal(got, want) {
			t.Errorf("issues?%s = %v, want %v", query, got, want)
		}
	}
	expect(t, s.Obs.Do("GET", base+"/issues?release=", nil), 400, "bad_request")
	expect(t, s.Obs.Do("GET", base+"/issues?release="+strings.Repeat("a", 201), nil), 400, "bad_request")
}
