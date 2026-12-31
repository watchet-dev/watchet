package spool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
		pending := s.Pending()
		if len(pending) != tc.remaining {
			t.Fatal(len(pending))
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

func TestS1_A16_SpoolRedactsEscapedCredential(t *testing.T) {
	c := clock.NewFake(time.Unix(10, 0))
	dir := t.TempDir()
	s, err := Open(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	canary := strings.Repeat("A", 43)
	frame := proto.Envelope{
		V: 1, Type: "report", ID: fmt.Sprintf("%026d", 1),
		Data: json.RawMessage(`{"literal":"wta_` + canary + `","escaped":"w\u0074a_` + canary + `"}`),
	}
	if err := s.Put(frame); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	pending := s.Pending()
	if len(pending) != 1 {
		t.Fatalf("pending frames = %d", len(pending))
	}
	var values map[string]string
	if err := json.Unmarshal(pending[0].Data, &values); err != nil || values["literal"] != "wta_***" || values["escaped"] != "wta_***" {
		t.Fatal("spooled report did not redact both credential spellings")
	}
}

func TestS1_AGT_14_DamagedFilesAreSetAside(t *testing.T) {
	dir := t.TempDir()
	c := clock.NewFake(time.Unix(10, 0))
	s, err := Open(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 4)
	for i := range ids {
		ids[i] = fmt.Sprintf("%026d", i)
		if err := s.Put(proto.Envelope{V: 1, Type: "report", ID: ids[i], Data: json.RawMessage("{}")}); err != nil {
			t.Fatal(err)
		}
	}
	files := filepath.Join(dir, "spool")
	copied, err := os.ReadFile(filepath.Join(files, ids[3]+".json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{ids[0]: nil, ids[1]: []byte(`{"v":1,`), ids[2]: copied} {
		if err := os.WriteFile(filepath.Join(files, name+".json"), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(files, "folder.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, c)
	if err != nil {
		t.Fatalf("a damaged spool stops the agent: %v", err)
	}
	if pending := s.Pending(); len(pending) != 1 || pending[0].ID != ids[3] {
		t.Fatalf("pending = %+v", pending)
	}
	if n, dropped := s.Stats(); n != 1 || dropped != 4 {
		t.Fatalf("entries=%d dropped=%d", n, dropped)
	}
	aside, err := filepath.Glob(filepath.Join(files, "*.bad"))
	if err != nil || len(aside) != 4 {
		t.Fatalf("set aside: %v, %v", aside, err)
	}
}
