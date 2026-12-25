package ratelimit

import (
	"fmt"
	"net/netip"
	"testing"
)

func TestS0_AUTH_28_InWork(t *testing.T) {
	t.Parallel()
	w := NewInWork(2, 3, 5)
	var leaves []func()
	enter := func(ip string, want bool) {
		t.Helper()
		leave, ok := w.Enter(netip.MustParseAddr(ip))
		if ok != want {
			t.Fatalf("%s admitted = %v, want %v", ip, ok, want)
		}
		if ok {
			leaves = append(leaves, leave)
		}
	}
	enter("192.0.2.1", true)
	enter("192.0.2.1", true)
	enter("192.0.2.1", false)
	leaves[0]()
	leaves[0]() // a second call changes nothing
	enter("192.0.2.1", true)
	enter("192.0.2.1", false)
	// The /64s of one IPv6 customer share a limit.
	for i := range 3 {
		enter(fmt.Sprintf("2001:db8:1:%x::1", i), true)
	}
	enter("2001:db8:1:9::1", false)
	enter("198.51.100.1", false) // the hub's limit
	for _, leave := range leaves {
		leave()
	}
	if w.total != 0 || len(w.keys) != 0 {
		t.Fatalf("%d requests and %d keys left", w.total, len(w.keys))
	}
}
