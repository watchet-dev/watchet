package quota_test

import (
	"net/http"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/quota"
)

func TestS5_BUD_1_BackupQuotaRegistration(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	actors := h.Seed()
	path := "/api/watchet/workspaces/" + actors.W.ID + "/limits"
	assertLimit := func(want int) {
		t.Helper()
		var limits quota.Limits
		res := actors.Adm.Do(http.MethodGet, path, nil)
		res.Decode(&limits)
		got, ok := limits.Limits["backup_gb"]
		if res.Status() != http.StatusOK || !ok || got != want {
			t.Fatalf("backup quota = %d, present=%t, status=%d", got, ok, res.Status())
		}
	}
	assertLimit(20)
	body := map[string]any{"limits": map[string]int{"backup_gb": 0}}
	res := actors.Adm.Do(http.MethodPatch, path, body, apptest.Confirm("workspace.limits", actors.W.ID))
	if res.Status() != http.StatusOK {
		t.Fatalf("setting backup quota: %d %s", res.Status(), res.Code())
	}
	assertLimit(0)
}
