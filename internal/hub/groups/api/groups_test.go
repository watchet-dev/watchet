package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestS17_GRP_1_GroupNames(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	client := s.group("  Client X ")
	s.do(s.f.Dev, http.MethodPost, "/groups", map[string]string{"name": "client x"}, 409, "group_exists")
	cyrillic := s.group("Клиент")
	s.do(s.f.Dev, http.MethodPost, "/groups", map[string]string{"name": "КЛИЕНТ"}, 409, "group_exists")
	for _, name := range []string{"   ", strings.Repeat("я", 61), "Tab\tname"} {
		r := s.do(s.f.Dev, http.MethodPost, "/groups", map[string]string{"name": name}, 400, "validation")
		if fieldCode(t, r, "name") == "" {
			t.Fatalf("name %q: no name field error", name)
		}
	}
	s.group(strings.Repeat("я", 60))
	s.do(s.f.Dev, http.MethodPatch, "/groups/"+cyrillic, map[string]string{"name": "CLIENT X"}, 409, "group_exists")
	var renamed group
	s.do(s.f.Dev, http.MethodPatch, "/groups/"+client, map[string]string{"name": "CLIENT X"}, 200, "").Decode(&renamed)
	if renamed.Name != "CLIENT X" {
		t.Fatalf("renamed to %q", renamed.Name)
	}
	items := s.groups()
	if len(items) != 3 || items[0].Name != "CLIENT X" || items[1].Name != "Клиент" {
		t.Fatalf("groups not listed by name: %+v", items)
	}
	s.h.Exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<97)
 INSERT INTO item_groups (id, workspace_id, name, created, updated) SELECT 'g'||i, ?, 'Group '||i, 1, 1 FROM n`, s.f.W.ID)
	s.do(s.f.Dev, http.MethodPost, "/groups", map[string]string{"name": "One too many"}, 409, "group_limit")
	if n := len(s.groups()); n != 100 {
		t.Fatalf("%d groups, want 100", n)
	}
}

func TestS17_GRP_2_GroupPermissions(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	id := s.group("Client X")
	s.do(s.f.Obs, http.MethodGet, "/groups", nil, 200, "")
	s.do(s.f.Obs, http.MethodPost, "/groups", map[string]string{"name": "Observer"}, 403, "forbidden")
	s.do(s.f.Obs, http.MethodPatch, "/groups/"+id, map[string]string{"name": "Observer"}, 403, "forbidden")
	s.do(s.f.Obs, http.MethodDelete, "/groups/"+id, nil, 403, "forbidden")
	s.do(s.f.Other, http.MethodGet, "/groups", nil, 404, "not_found")
	other := "/api/watchet/w/" + s.f.W2.Slug + "/groups"
	var foreign group
	r := s.f.Other.Do(http.MethodPost, other, map[string]string{"name": "Foreign"})
	want(t, r, 201, "")
	r.Decode(&foreign)
	s.do(s.f.Dev, http.MethodPatch, "/groups/"+foreign.ID, map[string]string{"name": "Taken"}, 404, "not_found")
	s.do(s.f.Dev, http.MethodDelete, "/groups/"+foreign.ID, nil, 404, "not_found")
	s.limit("sites.manage", "servers.manage", "heartbeats.manage")
	s.do(s.f.Dev, http.MethodPost, "/groups", map[string]string{"name": "Without"}, 403, "forbidden")
	s.do(s.f.Dev, http.MethodPatch, "/groups/"+id, map[string]string{"name": "Without"}, 403, "forbidden")
	s.do(s.f.Dev, http.MethodDelete, "/groups/"+id, nil, 403, "forbidden")
	s.do(s.f.Dev, http.MethodGet, "/groups", nil, 200, "")
	s.limit("groups.manage")
	s.do(s.f.Dev, http.MethodPost, "/groups", map[string]string{"name": "With the key"}, 201, "")
	s.do(s.f.Dev, http.MethodPatch, "/groups/"+id, map[string]string{"name": "Client Y"}, 200, "")
	s.do(s.f.Dev, http.MethodPatch, "/groups/"+id, map[string]string{"name": "Client Y"}, 200, "")
	s.do(s.f.Dev, http.MethodDelete, "/groups/"+id, nil, 204, "")
	rows := s.h.Read(t, "SELECT action, meta FROM audit_log WHERE target_type='group' AND target_id=? ORDER BY id", id)
	if len(rows) != 3 || rows[0]["action"] != "group.create" || rows[1]["action"] != "group.rename" ||
		rows[2]["action"] != "group.delete" || !strings.Contains(rows[2]["meta"].(string), `"Client Y"`) {
		t.Fatalf("audit = %v", rows)
	}
}

func TestS17_GRP_3_DeleteLeavesItems(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	id := s.group("Client X")
	site := s.site("https://localhost/", id)
	target := s.target("one.test", id)
	srv := s.server("Server", id)
	beat := s.heartbeat("Backup job", id)
	s.do(s.f.Dev, http.MethodPost, "/sites/"+site.ID+"/pause", nil, 200, "")
	counts := s.groups()[0].Counts
	if counts.Sites != 1 || counts.SSL != 1 || counts.Servers != 1 || counts.Heartbeats != 1 {
		t.Fatalf("counts = %+v", counts)
	}
	before := s.h.Read(t, "SELECT config_rev, paused FROM sites WHERE id=?", site.ID)[0]
	s.do(s.f.Dev, http.MethodDelete, "/groups/"+id, nil, 204, "")
	for _, path := range []string{"/sites/" + site.ID, "/ssl/" + target.ID, "/servers/" + srv.ID, "/heartbeats/" + beat.ID} {
		if v := s.get(path); v.GroupID != nil {
			t.Errorf("%s still in group %s", path, *v.GroupID)
		}
	}
	after := s.h.Read(t, "SELECT config_rev, paused FROM sites WHERE id=?", site.ID)[0]
	if after["config_rev"] != before["config_rev"] || after["paused"] != int64(1) {
		t.Fatalf("site changed: %v, then %v", before, after)
	}
	if len(s.groups()) != 0 {
		t.Fatal("group still listed")
	}
}

func TestS17_ITM_1_ItemsCarryGroup(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	id := s.group("Client X")
	var foreign group
	r := s.f.Other.Do(http.MethodPost, "/api/watchet/w/"+s.f.W2.Slug+"/groups", map[string]string{"name": "Foreign"})
	want(t, r, 201, "")
	r.Decode(&foreign)
	paths := map[string]string{
		"sites":      "/sites/" + s.site("https://localhost/", id).ID,
		"ssl":        "/ssl/" + s.target("one.test", id).ID,
		"servers":    "/servers/" + s.server("Server", id).ID,
		"heartbeats": "/heartbeats/" + s.heartbeat("Backup job", id).ID,
	}
	for kind, path := range paths {
		if v := s.get(path); !same(v.GroupID, id) {
			t.Errorf("%s: group %v after create", kind, v.GroupID)
		}
		var list struct{ Items []item }
		s.do(s.f.Obs, http.MethodGet, "/"+kind, nil, 200, "").Decode(&list)
		if !slicesHasGroup(list.Items, path, id) {
			t.Errorf("%s: list lacks the group", kind)
		}
		for _, bad := range []any{foreign.ID, "missing", 7} {
			r := s.do(s.f.Dev, http.MethodPatch, path, map[string]any{"group_id": bad}, 400, "validation")
			if code := fieldCode(t, r, "group_id"); code != "not_found" && code != "invalid" {
				t.Errorf("%s: group_id %v gave %s %s", kind, bad, r.Code(), code)
			}
		}
		s.do(s.f.Obs, http.MethodPatch, path, map[string]any{"group_id": nil}, 403, "forbidden")
		s.do(s.f.Dev, http.MethodPatch, path, map[string]any{"group_id": nil}, 200, "")
		if v := s.get(path); v.GroupID != nil {
			t.Errorf("%s: group not cleared", kind)
		}
		s.do(s.f.Dev, http.MethodPatch, path, map[string]any{"group_id": id}, 200, "")
		if v := s.get(path); !same(v.GroupID, id) {
			t.Errorf("%s: group not set by PATCH", kind)
		}
	}
	site := s.get(paths["sites"])
	r = s.do(s.f.Dev, http.MethodPatch, "/ssl/"+*site.SSLTargetID, map[string]any{"group_id": id}, 400, "validation")
	if code := fieldCode(t, r, "group_id"); code != "not_allowed" {
		t.Fatalf("automatic target group_id: %s", code)
	}
	s.do(s.f.Dev, http.MethodPost, "/sites", map[string]any{"url": "https://localhost/b", "group_id": "missing"}, 400, "validation")
	s.do(s.f.Dev, http.MethodPost, "/servers", map[string]any{"name": "Lost", "group_id": foreign.ID}, 400, "validation")
}

func slicesHasGroup(items []item, path, group string) bool {
	for _, v := range items {
		if strings.HasSuffix(path, "/"+v.ID) {
			return same(v.GroupID, group)
		}
	}
	return false
}

func TestS17_ITM_2_AutomaticTargetFollowsSites(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	a, b := s.group("A"), s.group("B")
	one := s.site("https://localhost/one", a)
	two := s.site("https://localhost/two", "")
	if one.SSLTargetID == nil || two.SSLTargetID == nil || *one.SSLTargetID != *two.SSLTargetID {
		t.Fatal("the sites do not share an automatic target")
	}
	path := "/ssl/" + *one.SSLTargetID
	check := func(want string) {
		t.Helper()
		if v := s.get(path); !v.AutoCreated || !same(v.GroupID, want) {
			t.Fatalf("automatic target group %v, want %q", v.GroupID, want)
		}
	}
	check("")
	s.do(s.f.Dev, http.MethodPatch, "/sites/"+two.ID, map[string]any{"group_id": b}, 200, "")
	check("")
	s.do(s.f.Dev, http.MethodPatch, "/sites/"+two.ID, map[string]any{"group_id": a}, 200, "")
	check(a)
	s.do(s.f.Dev, http.MethodPatch, path, map[string]any{"enabled": false}, 200, "")
	check(a)
	if rows := s.h.Read(t, "SELECT group_id FROM ssl_targets WHERE id=?", *one.SSLTargetID); rows[0]["group_id"] != nil {
		t.Fatalf("automatic target stored a group: %v", rows[0])
	}
	if counts := s.groups()[0].Counts; counts.Sites != 2 || counts.SSL != 0 {
		t.Fatalf("counts of A = %+v", counts)
	}
}
