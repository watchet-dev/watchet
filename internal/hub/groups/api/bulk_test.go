package api_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestS17_BLK_1_BulkRequests(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	id := s.group("Client X")
	one, two := s.heartbeat("One", ""), s.heartbeat("Two", "")
	many := make([]string, 101)
	for i := range many {
		many[i] = fmt.Sprintf("id-%d", i)
	}
	for _, body := range []map[string]any{
		{"action": "pause", "ids": []string{}},
		{"action": "pause", "ids": many},
		{"action": "pause", "ids": []string{one.ID, one.ID}},
		{"action": "pause", "ids": []string{""}},
		{"action": "archive", "ids": []string{one.ID}},
		{"action": "pause", "ids": []string{one.ID}, "group_id": id},
		{"action": "unmute", "ids": []string{one.ID}, "muted_until_ms": s.inAnHour()},
		{"action": "pause", "ids": []string{one.ID}, "extra": true},
	} {
		s.do(s.f.Dev, http.MethodPost, "/heartbeats/bulk", body, 400, "bad_request")
	}
	results := s.bulk("heartbeats", map[string]any{"action": "move", "ids": []string{two.ID, "missing", one.ID}, "group_id": id})
	if len(results) != 3 || results[0].ID != two.ID || !results[0].OK || results[1].ID != "missing" || results[1].OK ||
		results[1].Error.Code != "not_found" || results[2].ID != one.ID || !results[2].OK {
		t.Fatalf("results = %+v", results)
	}
}

func TestS17_BLK_2_BulkActionsPerType(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	id := s.group("Client X")
	sites := []string{s.site("https://localhost/a", "").ID, s.site("http://localhost/b", "").ID}
	targets := []string{s.target("one.test", "").ID, s.target("two.test", "").ID}
	servers := []string{s.server("One", "").ID, s.server("Two", "").ID}
	beats := []string{s.heartbeat("One", "").ID, s.heartbeat("Two", "").ID}
	until := s.inAnHour()
	run := func(kind, action string, ids []string, extra map[string]any) {
		t.Helper()
		body := map[string]any{"action": action, "ids": ids}
		for k, v := range extra {
			body[k] = v
		}
		for _, r := range s.bulk(kind, body) {
			if !r.OK {
				t.Fatalf("%s %s: %+v", kind, action, r)
			}
		}
	}
	check := func(kind string, ids []string, test func(item) bool, what string) {
		t.Helper()
		for _, x := range ids {
			if !test(s.get("/" + kind + "/" + x)) {
				t.Fatalf("%s %s: not %s", kind, x, what)
			}
		}
	}
	for kind, ids := range map[string][]string{"sites": sites, "ssl": targets, "servers": servers, "heartbeats": beats} {
		run(kind, "move", ids, map[string]any{"group_id": id})
		check(kind, ids, func(v item) bool { return same(v.GroupID, id) }, "moved")
		run(kind, "mute", ids, map[string]any{"muted_until_ms": until})
		check(kind, ids, func(v item) bool { return v.MutedUntilMS != nil && *v.MutedUntilMS == until }, "muted")
		run(kind, "unmute", ids, nil)
		check(kind, ids, func(v item) bool { return v.MutedUntilMS == nil }, "unmuted")
		run(kind, "move", ids, map[string]any{"group_id": nil})
		check(kind, ids, func(v item) bool { return v.GroupID == nil }, "out of the group")
	}
	run("sites", "pause", sites, nil)
	check("sites", sites, func(v item) bool { return v.Paused && v.Status == "paused" }, "paused")
	run("sites", "resume", sites, nil)
	check("sites", sites, func(v item) bool { return !v.Paused }, "resumed")
	run("ssl", "pause", targets, nil)
	check("ssl", targets, func(v item) bool { return !v.Enabled }, "switched off")
	run("ssl", "resume", targets, nil)
	check("ssl", targets, func(v item) bool { return v.Enabled }, "switched on")
	run("heartbeats", "pause", beats, nil)
	check("heartbeats", beats, func(v item) bool { return v.Paused }, "paused")
	run("heartbeats", "resume", beats, nil)
	check("heartbeats", beats, func(v item) bool { return !v.Paused }, "resumed")
	for _, action := range []string{"pause", "resume", "delete"} {
		s.do(s.f.Dev, http.MethodPost, "/servers/bulk", map[string]any{"action": action, "ids": servers}, 400, "bad_request")
	}
	s.do(s.f.Dev, http.MethodPost, "/sites/bulk", map[string]any{"action": "move", "ids": sites}, 400, "validation")
	s.do(s.f.Dev, http.MethodPost, "/sites/bulk", map[string]any{"action": "move", "ids": sites, "group_id": "missing"}, 400, "validation")
	s.do(s.f.Dev, http.MethodPost, "/sites/bulk", map[string]any{"action": "mute", "ids": sites}, 400, "validation")
	past := s.h.Clock().Now().UnixMilli() - 1
	s.do(s.f.Dev, http.MethodPost, "/sites/bulk", map[string]any{"action": "mute", "ids": sites, "muted_until_ms": past}, 400, "validation")
	check("sites", sites, func(v item) bool { return v.GroupID == nil && v.MutedUntilMS == nil }, "left alone by refused requests")
	for kind, ids := range map[string][]string{"sites": sites, "ssl": targets, "heartbeats": beats} {
		run(kind, "delete", ids, nil)
		for _, x := range ids {
			s.do(s.f.Obs, http.MethodGet, "/"+kind+"/"+x, nil, 404, "not_found")
		}
	}
}

func TestS17_BLK_3_ItemsApplyAlone(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	id := s.group("Client X")
	site := s.site("https://localhost/", "")
	auto, own := *site.SSLTargetID, s.target("one.test", "").ID
	results := outcome(s.bulk("ssl", map[string]any{"action": "move", "ids": []string{auto, own}, "group_id": id}))
	if results[auto] != "not_allowed" || results[own] != "" {
		t.Fatalf("move = %v", results)
	}
	results = outcome(s.bulk("ssl", map[string]any{"action": "mute", "ids": []string{auto, own}, "muted_until_ms": s.inAnHour()}))
	if results[auto] != "not_allowed" || results[own] != "" {
		t.Fatalf("mute = %v", results)
	}
	results = outcome(s.bulk("ssl", map[string]any{"action": "delete", "ids": []string{auto, own, "missing"}}))
	if results[auto] != "ssl_target_linked" || results[own] != "" || results["missing"] != "not_found" {
		t.Fatalf("delete = %v", results)
	}
	s.h.Exec(t, "UPDATE site_state SET consecutive_fails=2 WHERE site_id=?", site.ID)
	rev := s.h.Read(t, "SELECT config_rev FROM sites WHERE id=?", site.ID)[0]["config_rev"]
	until := s.inAnHour()
	repeat := func(body map[string]any) {
		t.Helper()
		body["ids"] = []string{site.ID}
		for range 2 {
			if r := s.bulk("sites", body); !r[0].OK {
				t.Fatalf("%v: %+v", body, r)
			}
		}
	}
	repeat(map[string]any{"action": "move", "group_id": id})
	row := s.h.Read(t, `SELECT s.config_rev, st.consecutive_fails FROM sites s JOIN site_state st ON st.site_id=s.id WHERE s.id=?`, site.ID)[0]
	if row["config_rev"] != rev || row["consecutive_fails"] != int64(2) {
		t.Fatalf("a move changed more than the group: %v (revision %v before)", row, rev)
	}
	repeat(map[string]any{"action": "pause"})
	repeat(map[string]any{"action": "mute", "muted_until_ms": until})
	if got := s.audits(site.ID); !slices.Equal(got, []string{"site.create", "site.update", "site.pause", "site.update"}) {
		t.Fatalf("audit after repeated requests = %v", got)
	}
	beat := s.heartbeat("Backup job", "")
	for range 2 {
		s.bulk("heartbeats", map[string]any{"action": "pause", "ids": []string{beat.ID}})
		s.bulk("heartbeats", map[string]any{"action": "move", "ids": []string{beat.ID}, "group_id": id})
	}
	if got := s.audits(beat.ID); !slices.Equal(got, []string{"heartbeat.create", "heartbeat.pause", "heartbeat.update"}) {
		t.Fatalf("heartbeat audit after repeated requests = %v", got)
	}
	for range 2 {
		results = outcome(s.bulk("heartbeats", map[string]any{"action": "delete", "ids": []string{beat.ID}}))
	}
	if results[beat.ID] != "not_found" {
		t.Fatalf("second delete = %v", results)
	}
}

func TestS17_BLK_4_BulkNeedsManagePermission(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	site, target := s.site("https://localhost/", ""), s.target("one.test", "")
	srv, beat := s.server("Server", ""), s.heartbeat("Backup job", "")
	ids := map[string]string{"sites": site.ID, "ssl": target.ID, "servers": srv.ID, "heartbeats": beat.ID}
	permission := map[string]string{"sites": "sites.manage", "ssl": "sites.manage", "servers": "servers.manage", "heartbeats": "heartbeats.manage"}
	until := s.inAnHour()
	body := func(kind string) map[string]any {
		return map[string]any{"action": "mute", "ids": []string{ids[kind]}, "muted_until_ms": until}
	}
	for kind := range ids {
		s.do(s.f.Obs, http.MethodPost, "/"+kind+"/bulk", body(kind), 403, "forbidden")
		s.do(s.f.Other, http.MethodPost, "/"+kind+"/bulk", body(kind), 404, "not_found")
	}
	for kind := range ids {
		s.limit("errors.triage")
		s.do(s.f.Dev, http.MethodPost, "/"+kind+"/bulk", body(kind), 403, "forbidden")
		if v := s.get("/" + kind + "/" + ids[kind]); v.MutedUntilMS != nil {
			t.Fatalf("%s muted without the permission", kind)
		}
		s.limit(permission[kind])
		if r := s.bulk(kind, body(kind)); !r[0].OK {
			t.Fatalf("%s with %s: %+v", kind, permission[kind], r)
		}
	}
}

func TestS17_BLK_4_BulkCountsOneWrite(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	missing := []string{"a", "b", "c", "d", "e"}
	for range 20 {
		for _, r := range s.bulk("sites", map[string]any{"action": "pause", "ids": missing}) {
			if r.Error == nil || r.Error.Code != "not_found" {
				t.Fatalf("result %+v", r)
			}
		}
	}
	s.do(s.f.Dev, http.MethodPost, "/sites/bulk", map[string]any{"action": "pause", "ids": missing}, 429, "rate_limited")
	s.bulk("ssl", map[string]any{"action": "pause", "ids": missing})
}
