package app

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

// hiddenSamples holds a valid value for every config key that /system must not show as is. A key marked hidden
// without a sample here fails the test, so a new secret cannot reach the page untested.
var hiddenSamples = map[string]string{
	"WATCHET_ENCRYPTION_KEY":      strings.Repeat("ab", 32),
	"WATCHET_ENCRYPTION_KEYS_OLD": strings.Repeat("cd", 32),
	"WATCHET_METRICS_TOKEN":       "metrics-token-fixture-0123456789abcdef",
	"WATCHET_HEARTBEAT_URL":       "https://heartbeat.example/fixture-secret-path",
}

func TestS0_OBS_3_SystemConfigHidesSecrets(t *testing.T) {
	for _, key := range configKeys {
		_, sampled := hiddenSamples[key.env]
		if key.show != showValue && !sampled {
			t.Errorf("%s is hidden on /system but has no sample in hiddenSamples", key.env)
		}
		if key.show == showValue && sampled {
			t.Errorf("%s has a secret sample but is shown as is", key.env)
		}
	}
	cfg, err := LoadConfig(nil, envLookup(hiddenSamples))
	if err != nil {
		t.Fatal(err)
	}
	entries := (&App{Config: cfg}).systemConfig()
	body, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	for env, value := range hiddenSamples {
		if strings.Contains(string(body), value) {
			t.Errorf("/system shows the value of %s", env)
		}
	}
	shown := map[string]string{}
	for _, e := range entries {
		shown[e.Key] = e.Value
	}
	heartbeat, err := url.Parse(hiddenSamples["WATCHET_HEARTBEAT_URL"])
	if err != nil {
		t.Fatal(err)
	}
	for env, want := range map[string]string{
		"WATCHET_ENCRYPTION_KEY":      "set",
		"WATCHET_ENCRYPTION_KEYS_OLD": "set",
		"WATCHET_METRICS_TOKEN":       "set",
		"WATCHET_HEARTBEAT_URL":       heartbeat.Host,
		"WATCHET_LOG_LEVEL":           "info",
	} {
		if shown[env] != want {
			t.Errorf("%s shown as %q, want %q", env, shown[env], want)
		}
	}
	if strings.Contains(string(body), heartbeat.Path) {
		t.Error("/system shows the heartbeat URL path")
	}
}
