package probe

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestS11_PNG_2_EchoMessages(t *testing.T) {
	t.Parallel()
	for _, v6 := range []bool{false, true} {
		req := echoRequest(v6, 0x1234, 0xfffe)
		if len(req) != echoHeader+16 || binary.BigEndian.Uint16(req[4:]) != 0x1234 || binary.BigEndian.Uint16(req[6:]) != 0xfffe ||
			!bytes.Equal(req[echoHeader:], pingPayload) {
			t.Fatalf("request %x", req)
		}
		if !v6 && (req[0] != echoRequest4 || checksum(req) != 0) {
			t.Fatalf("IPv4 request %x has a wrong type or checksum", req)
		}
		if v6 && req[0] != echoRequest6 {
			t.Fatalf("IPv6 request %x", req)
		}
		if _, _, ok := parseEchoReply(v6, req); ok {
			t.Fatal("a request parsed as a reply")
		}
		reply := append([]byte(nil), req...)
		reply[0] = echoReply4
		if v6 {
			reply[0] = echoReply6
		}
		if id, seq, ok := parseEchoReply(v6, reply); !ok || id != 0x1234 || seq != 0xfffe {
			t.Fatalf("reply = %x %x %v", id, seq, ok)
		}
		if _, _, ok := parseEchoReply(!v6, reply); ok {
			t.Fatal("a reply of the other family matched")
		}
		reply[1] = 3
		if _, _, ok := parseEchoReply(v6, reply); ok {
			t.Fatal("a reply with a code matched")
		}
	}
}

func FuzzParseEchoReply(f *testing.F) {
	for _, v6 := range []bool{false, true} {
		reply := echoRequest(v6, 7, 9)
		reply[0] = echoReply4
		if v6 {
			reply[0] = echoReply6
		}
		f.Add(v6, reply)
		f.Add(v6, reply[:echoHeader])
	}
	f.Add(false, []byte{})
	f.Add(true, []byte{0x81})
	f.Fuzz(func(t *testing.T, v6 bool, msg []byte) {
		id, seq, ok := parseEchoReply(v6, msg)
		if !ok {
			return
		}
		want := echoRequest(v6, id, seq)
		want[0], want[2], want[3] = msg[0], msg[2], msg[3]
		if !bytes.Equal(msg, want) {
			t.Fatalf("accepted %x, which is not an echo reply of %d/%d with the payload", msg, id, seq)
		}
	})
}
