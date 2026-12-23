package api_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS4_API_15_S4_API_16_HistogramsOfManyProjects(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors/projects"
	create := func(name string) string {
		t.Helper()
		var project struct{ ID string }
		expect(t, s.Dev.Do("POST", base, map[string]string{"name": name}), 201, "").Decode(&project)
		return project.ID
	}
	busy, quiet, gone := create("Busy"), create("Quiet"), create("Gone")
	h.Exec(t, `UPDATE error_projects SET deleted_ms=1 WHERE id='`+gone+`'`)
	send := func() string {
		t.Helper()
		var event struct {
			IssueID string `json:"issue_id"`
		}
		expect(t, s.Dev.Do("POST", base+"/"+busy+"/test-event", nil), 200, "").Decode(&event)
		return event.IssueID
	}
	send()
	h.Clock().Advance(time.Hour)
	send()
	issue := send()

	var list struct {
		Items []struct {
			ID   string
			Last *int64 `json:"last_event_ms"`
		}
	}
	expect(t, s.Obs.Do("GET", base, nil), 200, "").Decode(&list)
	if len(list.Items) != 2 || list.Items[0].Last == nil || list.Items[1].Last != nil {
		t.Fatalf("list = %+v", list)
	}

	type histogram struct {
		Step int     `json:"step_s"`
		TS   []int64 `json:"ts_ms"`
		N    []int64
	}
	issues := "/api/watchet/w/" + s.W.Slug + "/errors/issues/"
	var one histogram
	expect(t, s.Obs.Do("GET", issues+issue+"/histogram", nil), 200, "").Decode(&one)
	if len(one.N) != 24 || one.N[22] != 1 || one.N[23] != 2 {
		t.Fatalf("issue histogram = %+v", one)
	}
	// The counts belong to the project: they stay when its only issue is deleted.
	expect(t, s.Dev.Do("DELETE", issues+issue, nil), 204, "")
	var batch map[string]histogram
	expect(t, s.Obs.Do("GET", base+"/histogram?ids="+busy+","+quiet, nil), 200, "").Decode(&batch)
	empty := histogram{one.Step, one.TS, make([]int64, 24)}
	if want := map[string]histogram{busy: one, quiet: empty}; !reflect.DeepEqual(batch, want) {
		t.Fatalf("batch = %+v, want %+v", batch, want)
	}

	tooMany := strings.TrimSuffix(strings.Repeat(busy+",", 51), ",")
	for _, query := range []string{"", "?ids=", "?ids=" + busy + ",", "?ids=" + tooMany} {
		expect(t, s.Obs.Do("GET", base+"/histogram"+query, nil), 400, "bad_request")
	}
	for _, id := range []string{"missing", gone} {
		expect(t, s.Obs.Do("GET", base+"/histogram?ids="+busy+","+id, nil), 404, "not_found")
	}
	other := "/api/watchet/w/" + s.W2.Slug + "/errors/projects/histogram?ids=" + busy
	expect(t, s.Other.Do("GET", other, nil), 404, "not_found")
}
