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

func TestS1_SRV_12_UpdateAvailable(t *testing.T) {
	for _, c := range []struct {
		agent, hub string
		want       bool
	}{
		{"0.1.0", "0.2.0", true},
		{"0.1.9", "0.1.10", true},
		{"0.1.0", "0.1.0-3-gabc1234", true},
		{"0.1.0-1-gdef5678", "0.1.0-3-gabc1234", true},
		{"0.1.0-3-gabc1234", "0.1.0-3-gabc1234", false},
		{"0.2.0", "0.1.0", false},
		{"main", "0.1.0", true},
		{"dev", "0.1.0", true},
		{"", "0.1.0", false},
		{"0.1.0", "dev", false},
		{"main", "main", false},
	} {
		if got := updateAvailable(c.agent, c.hub); got != c.want {
			t.Errorf("%q < %q: %v", c.agent, c.hub, got)
		}
	}
	item := Server{AgentVersion: "main"}
	setServerStatus(&item, "", "0.1.0", "curl x | sudo sh", 0)
	if !item.UpdateAvailable || item.UpdateCmd != "curl x | sudo sh" {
		t.Errorf("behind the hub: %v %q", item.UpdateAvailable, item.UpdateCmd)
	}
	item = Server{AgentVersion: "0.1.0"}
	setServerStatus(&item, "", "0.1.0", "curl x | sudo sh", 0)
	if item.UpdateAvailable || item.UpdateCmd != "" {
		t.Errorf("same as the hub: %v %q", item.UpdateAvailable, item.UpdateCmd)
	}
}
