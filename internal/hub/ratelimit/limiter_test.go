package ratelimit

import (
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

func TestS0_RL_1_TokensAndRetry(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(0, 0))
	l := New(c, Rule{Name: "test", Events: 2, Per: time.Second, Burst: 1}, 10)
	if ok, _ := l.Check("a"); !ok {
		t.Fatal("initial check denied")
	}
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("check spent a token")
	}
	c.Advance(125 * time.Millisecond)
	if ok, retry := l.Allow("a"); ok || retry != 375*time.Millisecond {
		t.Fatalf("Allow = %t, %v", ok, retry)
	}
	l.Charge("a")
	l.Charge("a")
	if ok, retry := l.Check("a"); ok || retry != 500*time.Millisecond {
		t.Fatalf("Check after Charge = %t, %v", ok, retry)
	}
	c.Advance(500 * time.Millisecond)
	if ok, retry := l.Allow("a"); !ok || retry != 0 {
		t.Fatalf("Allow after refill = %t, %v", ok, retry)
	}
	l.Reset("a")
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("Reset did not restore a full bucket")
	}
}

func TestS0_RL_1_RefundReturnsReservedToken(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(0, 0))
	l := New(c, Rule{Name: "test", Events: 2, Per: time.Second}, 10)
	l.Allow("a")
	l.Allow("a")
	c.Advance(250 * time.Millisecond)
	l.Refund("a")
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("refund did not return the token")
	}
	if ok, retry := l.Check("a"); ok || retry != 250*time.Millisecond {
		t.Fatalf("refund lost refill progress: %t, %v", ok, retry)
	}
	l.Reset("a")
	l.Refund("a")
	l.Allow("a")
	l.Allow("a")
	if ok, _ := l.Check("a"); ok {
		t.Fatal("refund raised a bucket above its burst")
	}
}

func TestS0_RL_2_BoundAndLRU(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(0, 0))
	l := New(c, Rule{Events: 1, Per: time.Hour}, 3)
	for _, key := range []string{"first", "second", "third"} {
		l.Allow(key)
	}
	l.Check("first")
	l.Allow("fourth")
	if _, kept := l.buckets["second"]; kept || len(l.buckets) != 3 {
		t.Fatal("least recently used bucket was retained")
	}
	for i := range 30 {
		l.Allow(strconv.Itoa(i))
		if len(l.buckets) > 3 {
			t.Fatal("key limit exceeded")
		}
	}
	c.Advance(time.Hour)
	l.Allow("new")
	if len(l.buckets) != 1 {
		t.Fatal("sweep did not remove full buckets")
	}
}

func TestS0_RL_3_ConcurrentAllowance(t *testing.T) {
	t.Parallel()
	l := New(clock.NewFake(time.Unix(0, 0)), Rule{Events: 3, Per: time.Minute}, 10)
	var wg sync.WaitGroup
	var allowed atomic.Int32
	for i := range 100 {
		wg.Go(func() {
			if ok, _ := l.Allow(strconv.Itoa(i % 10)); ok {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if got := allowed.Load(); got != 30 {
		t.Fatalf("allowed %d, want 30", got)
	}
}

func TestS0_RL_4_IPKey(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ address, key string }{
		{"1.2.3.4", "1.2.3.4"},
		{"::ffff:1.2.3.4", "1.2.3.4"},
		{"2001:db8:1:2::1", "2001:db8:1:2::/64"},
		{"2001:db8:1:2::ffff", "2001:db8:1:2::/64"},
	} {
		if key := IPKey(netip.MustParseAddr(tc.address)); key != tc.key {
			t.Errorf("IPKey(%s) = %s, want %s", tc.address, key, tc.key)
		}
	}
}
