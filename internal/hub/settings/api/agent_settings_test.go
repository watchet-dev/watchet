package api_test

import (
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS1_SRV_11_AgentSettingsPatch(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	for _, fields := range []map[string]any{{"agent_min_version": "1.2"}, {"agent_min_version": "1.2.3-rc"}, {"retention_commands_d": 0}, {"retention_commands_d": 3651}} {
		expect(t, admin.Do("PATCH", settingsPath, fields), 400, "validation")
	}
	expect(t, admin.Do("PATCH", settingsPath, map[string]any{"agent_min_version": "2.3.4", "retention_commands_d": 44}), 200, "")
	resp := admin.Do("GET", settingsPath, nil)
	expect(t, resp, 200, "")
	var got struct {
		Version   string `json:"agent_min_version"`
		Retention int    `json:"retention_commands_d"`
	}
	resp.Decode(&got)
	if got.Version != "2.3.4" || got.Retention != 44 {
		t.Fatalf("settings = %+v", got)
	}
	rows := h.Read(t, "SELECT meta FROM audit_log WHERE action='settings.update'")
	if len(rows) != 1 || !strings.Contains(rows[0]["meta"].(string), "agent_min_version") || !strings.Contains(rows[0]["meta"].(string), "retention_commands_d") {
		t.Fatal("updated field names missing from audit")
	}
}
