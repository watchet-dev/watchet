package conn

import (
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS1_AGT_6_Backoff(t *testing.T) {
	c := clock.NewFake(time.Unix(1, 0))
	var b backoff
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		if got := b.next(0, 0, 0, func(n time.Duration) time.Duration { return n }); got != want*time.Second {
			t.Fatal(got, want)
		}
	}
	for _, p := range [][2]int{{401, 0}, {0, proto.CloseRevoked}, {0, proto.CloseDeleted}, {0, proto.CloseUnsupported}} {
		if got := b.next(0, p[0], p[1], jitter); got != 10*time.Minute {
			t.Fatal(got)
		}
	}
	start := c.Now()
	c.Advance(5 * time.Minute)
	if got := b.next(c.Now().Sub(start), 0, proto.CloseReplaced, func(n time.Duration) time.Duration { return n }); got != time.Second {
		t.Fatal(got)
	}
	for range 100 {
		if got := jitter(time.Second); got < 0 || got > time.Second {
			t.Fatal(got)
		}
	}
}
