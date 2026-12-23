package egress

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestS22_QRY_1_HubNameServers(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		conf string
		want []string
	}{
		"servers in order, at most three": {
			"# comment\nsearch corp.example\nnameserver 1.1.1.1\n nameserver 2606:4700:4700::1111 # note\nnameserver bad\n" +
				"options ndots:2\nnameserver 9.9.9.9\nnameserver 8.8.8.8\n",
			[]string{"1.1.1.1:53", "[2606:4700:4700::1111]:53", "9.9.9.9:53"},
		},
		"none": {"search corp.example\n", []string{"127.0.0.1:53"}},
	} {
		path := filepath.Join(t.TempDir(), "resolv.conf")
		if err := os.WriteFile(path, []byte(tc.conf), 0o600); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, server := range readResolvers(path) {
			got = append(got, server.String())
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	if got := readResolvers(filepath.Join(t.TempDir(), "missing")); len(got) != 1 || got[0].String() != "127.0.0.1:53" {
		t.Errorf("missing file: %v", got)
	}
}

func TestS22_SEC_1_PublicAddr(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"1.1.1.1": true, "2606:4700:4700::1111": true, "::ffff:1.1.1.1": true, "64:ff9b::101:101": true,
		"10.0.0.1": false, "172.18.0.3": false, "192.168.1.1": false, "100.64.0.1": false, "127.0.0.1": false, "::1": false,
		"169.254.169.254": false, "fd00::1": false, "fe80::1": false, "192.0.2.1": false, "0.0.0.0": false,
		"255.255.255.255": false, "224.0.0.1": false, "::ffff:10.0.0.1": false, "64:ff9b::a00:1": false, "2002:a00:1::": false,
	} {
		if got := PublicAddr(netip.MustParseAddr(text)); got != want {
			t.Errorf("PublicAddr(%s) = %v", text, got)
		}
	}
}
