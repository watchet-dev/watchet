package spool

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS1_AGT_14_SpoolBoundsAndRestart(t *testing.T) {
	for _, tc := range []struct{ count, length, remaining int }{
		{66, 0, 64}, {13, 480 << 10, 10},
	} {
		dir := t.TempDir()
		c := clock.NewFake(time.Unix(10, 0))
		s, err := Open(dir, c)
		if err != nil {
			t.Fatal(err)
		}
		for i := range tc.count {
			e := proto.Envelope{V: 1, Type: "report", ID: fmt.Sprintf("%026d", i), Data: json.RawMessage("{\"payload\":\"" + strings.Repeat("a", tc.length) + "\"}")}
			if err := s.Put(e); err != nil {
				t.Fatal(err)
			}
		}
		if n, dropped := s.Stats(); n != tc.remaining || dropped != uint64(tc.count-tc.remaining) {
			t.Fatal(n, dropped)
		}
		s, err = Open(dir, c)
		if err != nil {
			t.Fatal(err)
		}
		pending, err := s.Pending()
		if err != nil || len(pending) != tc.remaining {
			t.Fatal(len(pending), err)
		}
		for i, e := range pending {
			if e.ID != fmt.Sprintf("%026d", i+tc.count-tc.remaining) {
				t.Fatal(i, e.ID)
			}
		}
		if err := s.Ack(pending[0].ID); err != nil {
			t.Fatal(err)
		}
		if err := s.Ack(pending[0].ID); err != nil {
			t.Fatal(err)
		}
		if n, _ := s.Stats(); n != tc.remaining-1 {
			t.Fatal(n)
		}
	}
}
