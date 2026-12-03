package config

import (
	"strings"
	"testing"
)

func TestS1_AGT_1_S1_AGT_2_Config(t *testing.T) {
	token := "wta_" + strings.Repeat("x", 43)
	env := func(k string) string {
		return map[string]string{"WATCHET_AGENT_TOKEN": token, "WATCHET_HUB_URL": "https://env.test", "WATCHET_AGENT_DATA_DIR": "/env"}[k]
	}
	c, err := Parse([]string{"--hub-url", "http://node.ts.net/", "--data-dir", "/flag"}, env)
	if err != nil || c.Socket != "ws://node.ts.net/api/watchet/agent/ws" || c.DataDir != "/flag" || c.Token != token {
		t.Fatal("wrong config", err)
	}
	for _, value := range []string{"http://public.test", "ftp://localhost", "https://localhost/a", "https://name:pass@localhost", "https://localhost?", "https://localhost#", "https://:42"} {
		if _, err := Origin(value); err == nil {
			t.Errorf("accepted %s", value)
		}
	}
	if _, err := Parse([]string{"--token", token}, env); err == nil || strings.Contains(err.Error(), token) {
		t.Fatal("unsafe token flag")
	}
	if _, err := Parse(nil, func(k string) string {
		if k == "WATCHET_AGENT_TOKEN" {
			return "invalid"
		}
		return env(k)
	}); err == nil || err.Error() != "invalid WATCHET_AGENT_TOKEN" {
		t.Fatal(err)
	}
}
