package api_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS4_API_14_ProjectListCarriesUsage(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors"
	var busy, quiet struct{ ID string }
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "Busy"}), 201, "").Decode(&busy)
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "Quiet"}), 201, "").Decode(&quiet)
	var event struct {
		IssueID string `json:"issue_id"`
	}
	expect(t, s.Dev.Do("POST", base+"/projects/"+busy.ID+"/test-event", nil), 200, "").Decode(&event)
	expect(t, s.Dev.Do("POST", base+"/projects/"+busy.ID+"/test-event", nil), 200, "")
	expect(t, s.Dev.Do("PATCH", base+"/issues/"+event.IssueID, map[string]any{"status": "resolved"}), 200, "")

	type usage struct{ Events, Issues, Unresolved int64 }
	var list struct {
		Items []struct {
			ID    string
			Usage *usage
		}
	}
	expect(t, s.Obs.Do("GET", base+"/projects", nil), 200, "").Decode(&list)
	if len(list.Items) != 2 || list.Items[0].ID != busy.ID || list.Items[1].ID != quiet.ID {
		t.Fatalf("list = %+v", list)
	}
	want := map[string]usage{busy.ID: {2, 1, 0}, quiet.ID: {0, 0, 0}}
	for _, item := range list.Items {
		var detail struct{ Usage usage }
		expect(t, s.Obs.Do("GET", base+"/projects/"+item.ID, nil), 200, "").Decode(&detail)
		if item.Usage == nil || *item.Usage != want[item.ID] || detail.Usage != want[item.ID] {
			t.Fatalf("project %s: list %+v, detail %+v, want %+v", item.ID, item.Usage, detail.Usage, want[item.ID])
		}
	}
}
