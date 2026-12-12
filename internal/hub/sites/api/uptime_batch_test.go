package api_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS2_API_19_UptimeDaysOfManySites(t *testing.T) {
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

	type day struct {
		Day     string
		Pct     *float64
		AvgMS   *int64 `json:"avg_ms"`
		Partial bool
	}
	r := client.Do("GET", root+"sites/uptime?days=30&ids="+a+","+b, nil)
	expect(t, r, 200, "")
	var batch map[string][]day
	r.Decode(&batch)
	if len(batch) != 2 {
		t.Fatalf("batch = %s", r.Body())
	}
	for _, id := range []string{a, b} {
		r := client.Do("GET", root+"sites/"+id+"/uptime?days=30", nil)
		expect(t, r, 200, "")
		var one struct{ Days []day }
		r.Decode(&one)
		if len(one.Days) != 30 || !reflect.DeepEqual(batch[id], one.Days) {
			t.Fatalf("site %s: batch %v, route 99 %v", id, batch[id], one.Days)
		}
	}

	r = client.Do("GET", root+"sites/uptime?ids="+a, nil)
	expect(t, r, 200, "")
	r.Decode(&batch)
	if len(batch[a]) != 90 {
		t.Fatalf("default days = %d", len(batch[a]))
	}
	tooMany := strings.TrimSuffix(strings.Repeat(a+",", 51), ",")
	for _, query := range []string{"ids=" + tooMany, "ids=" + a + ",", "ids=", "ids=" + a + "&days=0", "ids=" + a + "&days=91"} {
		r := client.Do("GET", root+"sites/uptime?"+query, nil)
		if r.Status() != 400 {
			t.Fatalf("%s: status %d", query, r.Status())
		}
	}
	expect(t, client.Do("GET", root+"sites/uptime?ids="+a+",missing", nil), 404, "not_found")
}
