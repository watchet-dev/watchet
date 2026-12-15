package access_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS0_AUD_1_S0_AUD_2_S0_AUD_3_AuditViews(t *testing.T) {
	probes := new(matrixProbes)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(probes))
	s := h.Seed()
	ctx := t.Context()
	userID := h.Read(t, "SELECT id FROM users WHERE email = ?", "dev@test.local")[0]["id"].(string)
	if err := probes.app.DB.Write(ctx, func(tx *db.Tx) error {
		for _, action := range []string{"workspace.create", "member.add", "member.remove", "fixture.private"} {
			if _, err := access.InsertAudit(ctx, tx, access.NewAuditEntry{
				Actor: userID, WorkspaceID: &s.W.ID, IP: "192.0.2.44",
				Action: action, TargetType: "workspace", TargetID: s.W.ID,
				Meta: `{"fixture":"wti_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}`,
			}); err != nil {
				return err
			}
		}
		_, err := access.InsertAudit(ctx, tx, access.NewAuditEntry{Actor: "system", Action: "fixture.hub"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	type item struct {
		ID         int64
		IP, Action string
		Actor      struct {
			Kind  string
			ID    *string
			Email *string
		}
		Workspace *struct{ ID, Slug string }
		Target    struct{ Type, ID string }
		Meta      map[string]json.RawMessage
	}
	type page struct {
		Items []item
		Next  string `json:"next_cursor"`
	}
	get := func(client *apptest.Client, path string, actions ...string) page {
		t.Helper()
		r := client.Do("GET", path, nil)
		if r.Status() != 200 {
			t.Fatalf("%s: HTTP %d %s", path, r.Status(), r.Code())
		}
		var p page
		r.Decode(&p)
		got := make([]string, 0, len(p.Items))
		for idx, row := range p.Items {
			got = append(got, row.Action)
			if row.ID <= 0 || idx > 0 && row.ID >= p.Items[idx-1].ID || row.Meta == nil {
				t.Fatal("invalid audit row id, ordering or object metadata")
			}
		}
		if actions != nil && !slices.Equal(got, actions) {
			t.Fatalf("%s actions %v, want %v", path, got, actions)
		}
		return p
	}
	const hub = "/api/watchet/audit"
	workspace := "/api/watchet/w/" + s.W.Slug + "/audit"
	first := get(s.Dev, workspace+"?limit=1", "fixture.private")
	row := first.Items[0]
	if first.Next == "" || row.IP != "192.0.2.44" || row.Actor.Kind != "user" || row.Actor.ID == nil ||
		*row.Actor.ID != userID || row.Actor.Email == nil || *row.Actor.Email != "dev@test.local" ||
		row.Workspace == nil || row.Workspace.Slug != s.W.Slug || row.Workspace.ID != s.W.ID ||
		row.Target.Type != "workspace" || row.Target.ID != s.W.ID || string(row.Meta["fixture"]) != `"wti_***"` {
		t.Fatal("unexpected audit view")
	}
	get(s.Dev, workspace+"?cursor="+first.Next, "member.remove", "member.add", "workspace.create")
	get(s.Dev, workspace+"?action=member.add", "member.add")
	get(s.Dev, workspace+"?action=member.add&target="+s.W.ID, "member.add")
	get(s.Dev, workspace+"?target=other", []string{}...)
	for _, row := range get(s.Obs, workspace+"?action=member.", "member.remove", "member.add").Items {
		if row.IP != "" {
			t.Fatal("observer received client IP")
		}
	}
	get(s.Adm, workspace, "member.remove", "member.add", "workspace.create")
	get(s.Adm, hub+"?workspace="+s.W.Slug, "member.remove", "member.add", "workspace.create")
	get(s.Adm, hub+"?action=fixture.private")
	if p := get(s.Adm, hub+"?action=fixture.hub", "fixture.hub"); p.Items[0].Workspace != nil ||
		p.Items[0].Actor.Kind != "system" || p.Items[0].Actor.ID != nil {
		t.Fatal("invalid system actor or hub scope")
	}
	for _, route := range probes.router.Routes() {
		if route.Method != http.MethodGet && route.Method != http.MethodHead &&
			strings.Contains(route.Pattern, "/audit") {
			t.Errorf("unexpected audit write route: %s", route.Pattern)
		}
	}
	for _, path := range []string{hub, workspace} {
		for _, method := range []string{"POST", "PATCH", "DELETE"} {
			if r := s.Adm.Do(method, path, nil); r.Status() != 405 {
				t.Errorf("%s %s: HTTP %d", method, path, r.Status())
			}
		}
	}
}
