package servers

import "testing"

func TestS1_SRV_11_Outdated(t *testing.T) {
	for _, c := range []struct {
		version, min string
		want         bool
	}{
		{"1.2.3", "1.2.4", true},
		{"1.2.9", "1.2.10", true},
		{"1.20.0", "1.2.1", false},
		{"1.2.3-rc.1+pi", "1.2.3", false},
		{"0.2.0+dev", "1.0.0", true},
		{"dev", "1.0.0", false},
		{"1.0.0", "", false},
	} {
		if got := outdated(c.version, c.min); got != c.want {
			t.Errorf("%q < %q: %v", c.version, c.min, got)
		}
	}
}
