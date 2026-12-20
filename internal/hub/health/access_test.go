package health_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS0_HLT_1_DetailOnlyForAdmins(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	seed := h.Seed()
	for name, client := range map[string]*apptest.Client{"anonymous": h.Anon(), "observer": seed.Obs} {
		res := client.Do("GET", "/api/watchet/health", nil)
		if res.Status() != 200 || string(res.Body()) != "{\"ok\":true}\n" {
			t.Fatalf("%s: %d %s", name, res.Status(), res.Body())
		}
	}
	res := seed.Adm.Do("GET", "/api/watchet/health", nil)
	if res.Status() != 200 || !res.Contains(`"version":`) || !res.Contains(`"components":`) {
		t.Fatalf("admin: %d %s", res.Status(), res.Body())
	}
}
