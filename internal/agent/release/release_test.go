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
