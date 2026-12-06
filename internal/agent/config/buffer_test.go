package config

import (
	"strings"
	"testing"
	"time"
)

func TestS3_AGM_3_BufferEnvironment(t *testing.T) {
	for _, test := range []struct {
		value string
		want  time.Duration
	}{
		{"", time.Hour}, {"10m", 10 * time.Minute}, {"6h", 6 * time.Hour}, {"9m", 0}, {"7h", 0}, {"900", 0},
	} {
		cfg, err := Parse(nil, func(k string) string {
			return map[string]string{"WATCHET_HUB_URL": "https://hub.example", "WATCHET_AGENT_TOKEN": "wta_" + strings.Repeat("a", 43), "WATCHET_AGENT_BUFFER": test.value}[k]
		})
		if cfg.Buffer != test.want || (err != nil) != (test.want == 0) {
			t.Errorf("buffer %q: %+v %v", test.value, cfg, err)
		}
	}
}
