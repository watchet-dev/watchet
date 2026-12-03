package proto

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
)

const (
	sampleID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	sample   = `{"v":1,"type":"hello","id":"` + sampleID + `","re":null,"ts":42,"data":{}}`
)

func TestS1_PRO_1_PlainAllowed(t *testing.T) {
	for host, want := range map[string]bool{"localhost": true, "127.0.0.2": true, "[::1]": true, "[::ffff:10.1.2.3]": true, "100.100.1.2": true, "100.128.0.1": false, "Pi.tail.ts.net": true, ".ts.net": false, "ts.net": false, "": false, "example.org": false, "8.8.8.8": false} {
		if got := PlainAllowed(&url.URL{Host: host}); got != want {
			t.Errorf("%q: got %v, want %v", host, got, want)
		}
	}
}

func TestS1_PRO_2_EncodeLimit(t *testing.T) {
	if MaxFrame != 1<<20 || MaxMessage != 512<<10 {
		t.Fatal("wire limits changed")
	}
	e := Envelope{V: 1, Type: "report", ID: sampleID, Data: json.RawMessage(`{"x":"` + strings.Repeat("a", MaxMessage) + `"}`)}
	if _, err := Encode(e); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
}

func TestS1_PRO_3_Decode(t *testing.T) {
	for _, bad := range []string{"{", sample + "{}", strings.Replace(sample, `"v":1`, `"v":0`, 1), strings.Replace(sample, "hello", "Hello", 1), strings.Replace(sample, sampleID, "8"+sampleID[1:], 1), strings.Replace(sample, `"re":null`, `"re":"bad"`, 1), strings.Replace(sample, `"data":{}`, `"data":[]`, 1)} {
		if _, err := Decode([]byte(bad)); !errors.Is(err, ErrBadMessage) {
			t.Errorf("accepted %q: %v", bad, err)
		}
	}
	if _, err := Decode([]byte(sample[:len(sample)-1] + `,"future":true}`)); err != nil {
		t.Fatal(err)
	}
}

func TestS1_PRO_4_Directions(t *testing.T) {
	for want, names := range map[Direction][]string{AgentToHub: {"hello", "command_ack", "command_progress", "command_result", "report"}, HubToAgent: {"welcome", "config", "command"}, Both: {"ack", "error"}} {
		for _, name := range names {
			if dir, ok := DirectionOf(name); !ok || dir != want {
				t.Errorf("%s: %v %v", name, dir, ok)
			}
		}
	}
	if _, ok := DirectionOf("future"); ok {
		t.Fatal("unknown type has a direction")
	}
}

func TestS1_PRO_4_CommandProgressWireObject(t *testing.T) {
	var progress CommandProgress
	const wire = `{"percent":25}`
	if err := progress.UnmarshalJSON([]byte(wire)); err != nil {
		t.Fatal(err)
	}
	encoded, err := progress.MarshalJSON()
	if err != nil || string(encoded) != wire {
		t.Fatalf("progress wire data = %s, %v", encoded, err)
	}
}

func TestS1_PRO_5_Negotiate(t *testing.T) {
	for _, c := range []struct{ min, max, want int }{{1, 1, 1}, {1, 5, Current}, {Current + 1, Current + 3, 0}, {0, 0, 0}, {2, 1, 0}} {
		if got, ok := Negotiate(c.min, c.max); got != c.want || ok != (c.want > 0) {
			t.Errorf("%+v: %d %v", c, got, ok)
		}
	}
}

func TestS1_PRO_6_ValidateHello(t *testing.T) {
	good := Hello{AgentVersion: "1.2.3-rc+1", Protocol: ProtocolRange{Min: 1, Max: 1}, Host: Host{TZ: "UTC"}, Capabilities: []string{"backup"}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]func(*Hello){
		"version":   func(h *Hello) { h.AgentVersion = "bad version" },
		"range":     func(h *Hello) { h.Protocol.Max = 1001 },
		"hostname":  func(h *Hello) { h.Host.Hostname = strings.Repeat("ü", 65) },
		"cores":     func(h *Hello) { h.Host.Cores = 4097 },
		"memory":    func(h *Hello) { h.Host.MemTotal = -1 },
		"timezone":  func(h *Hello) { h.Host.TZ = "Invalid/Zone" },
		"duplicate": func(h *Hello) { h.Capabilities = []string{"backup", "backup"} },
		"syntax":    func(h *Hello) { h.Capabilities = []string{"not-valid"} },
	} {
		h := good
		bad(&h)
		if h.Validate() == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestS1_PRO_7_Constants(t *testing.T) {
	if CloseUnsupported != 4001 || CloseHello != 4002 || CloseRevoked != 4003 || CloseDeleted != 4005 || CloseReplaced != 4009 {
		t.Fatal("close codes changed")
	}
	if CodeBadMessage != "bad_message" || CodeUnsupportedVersion != "unsupported_version" || CodeUnauthorized != "unauthorized" || CodeBusy != "busy" || CodeUnknownCommand != "unknown_command" || CodeBadArgs != "bad_args" || CodeTimeout != "timeout" || CodeInternal != "internal" {
		t.Fatal("error codes changed")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte(sample))
	f.Add([]byte("{"))
	f.Fuzz(func(t *testing.T, frame []byte) {
		e, err := Decode(frame)
		if err != nil {
			return
		}
		encoded, err := Encode(e)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Decode(encoded)
		if err != nil || again.V != e.V || again.Type != e.Type || again.ID != e.ID {
			t.Fatalf("round trip failed: %v", err)
		}
	})
}
