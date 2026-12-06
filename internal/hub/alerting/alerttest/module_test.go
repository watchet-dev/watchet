package alerttest_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

const base = "/api/watchet/w/ws/t-alert/"

func openBody() map[string]any {
	return map[string]any{
		"source_id": "src1", "name": "Source", "kind": "test_down", "severity": "warning", "reason": "down",
	}
}

func count(t *testing.T, h *apptest.Hub, query string) int64 {
	t.Helper()
	return h.Read(t, query)[0]["n"].(int64)
}

func TestS1_WIRE_1_EngineAndMaintenanceAreWiredIntoTheApp(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	client := h.Login(apptest.AdminEmail, apptest.Password)

	if res := client.Do("POST", base+"open", openBody()); res.Status() != 200 {
		t.Fatalf("open: %d %s", res.Status(), res.Code())
	}
	if n := count(t, h, "SELECT count(*) AS n FROM incidents WHERE kind = 'test_down' AND state = 'open'"); n != 1 {
		t.Fatalf("open incidents = %d", n)
	}
	if n := count(t, h, "SELECT count(*) AS n FROM alerttest_rows"); n != 1 {
		t.Fatalf("test rows = %d", n)
	}
	if res := client.Do("POST", base+"resolve", openBody()); res.Status() != 200 {
		t.Fatalf("resolve: %d", res.Status())
	}
	if n := count(t, h, "SELECT count(*) AS n FROM incidents WHERE state = 'resolved'"); n != 1 {
		t.Fatalf("resolved incidents = %d", n)
	}
	for _, job := range []string{"alerting_remind", "alerting_hub_health", "maintenance_hourly"} {
		if job == "maintenance_hourly" {
			h.AwaitHourlyMetrics(t)
		}
		if err := h.RunJob(job); err != nil {
			t.Errorf("job %s: %v", job, err)
		}
	}
}

func TestS1_WIRE_1_FailAfterRollsBackRowAndIncident(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	client := h.Login(apptest.AdminEmail, apptest.Password)

	if res := client.Do("POST", base+"open?fail_after=1", openBody()); res.Status() == 200 {
		t.Fatal("fail_after succeeded")
	}
	if n := count(t, h, "SELECT count(*) AS n FROM incidents"); n != 0 {
		t.Fatalf("incidents after rollback = %d", n)
	}
	if n := count(t, h, "SELECT count(*) AS n FROM alerttest_rows"); n != 0 {
		t.Fatalf("test rows after rollback = %d", n)
	}
}

func TestS1_WIRE_1_RulesAreSeededOnceAcrossRestarts(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	rules := func() int64 { return count(t, h, "SELECT count(*) AS n FROM alert_rules") }
	h.Restart() // the workspace created by the fixture gets its rules at this start
	first := rules()
	if first < 2 {
		t.Fatalf("rules seeded = %d", first)
	}
	h.Restart()
	if second := rules(); second != first {
		t.Fatalf("rules after restart = %d, want %d", second, first)
	}
}
