package release

import "testing"

func TestS7_UPD_1_Downgrade(t *testing.T) {
	for _, v := range []string{"1.0.0", "1.9.9", "dev", "https://bad", "1.10.0;sh"} {
		if Newer(v, "1.9.9") {
			t.Fatal(v)
		}
	}
	if !Newer("v1.10.0", "1.9.9") {
		t.Fatal("upgrade")
	}
}

func TestS7_UPD_1_BuildAfterTag(t *testing.T) {
	cases := []struct {
		target, current string
		want            bool
	}{
		{"0.2.0", "0.1.0-5-gabc123", true},
		{"v0.2.0", "v0.1.0-5-gabc123", true},
		{"0.1.0", "0.1.0-5-gabc123", false},
		{"0.0.9", "0.1.0-5-gabc123", false},
		{"0.2.0-1-gabc123", "0.1.0", false},
		{"0.2.0", "main", false},
		{"0.2.0", "dev", false},
		{"0.2.0", "0.1.0-5-gxyz", false},
		{"0.2.0", "0.1.0-rc1", false},
	}
	for _, c := range cases {
		if got := Newer(c.target, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.target, c.current, got, c.want)
		}
	}
}

func TestS8_HUB_2_AgentReleaseOfABuild(t *testing.T) {
	for version, want := range map[string]string{
		"0.1.0":             "0.1.0",
		"v0.1.0":            "0.1.0",
		"0.1.0-3-gabc1234":  "0.1.0",
		"v1.20.3-12-gabcde": "1.20.3",
		"dev":               "",
		"main":              "",
		"":                  "",
		"0.1.0-rc1":         "",
		"0.1.0-3-gxyz":      "",
		"01.0.0":            "",
	} {
		if got := Base(version); got != want {
			t.Errorf("Base(%q) = %q, want %q", version, got, want)
		}
	}
}
