package probe

import (
	"bytes"
	"encoding/binary"
)

// An echo message (RFC 792, RFC 4443) as a ping socket sends and delivers it, without the IP header: type, code,
// checksum, identifier, sequence number, then the payload.
const (
	echoRequest4 = 8
	echoReply4   = 0
	echoRequest6 = 128
	echoReply6   = 129
	echoHeader   = 8
)

// pingPayload is the fixed payload of every echo request (S11-PNG-1); a reply must carry it back.
var pingPayload = []byte("watchet ping v1\n")

// echoRequest builds one echo request. The kernel replaces the identifier with the socket's and fills the
// ICMPv6 checksum; the IPv4 checksum is computed here as on the wire.
func echoRequest(v6 bool, id, seq uint16) []byte {
	msg := make([]byte, echoHeader+len(pingPayload))
	msg[0] = echoRequest4
	if v6 {
		msg[0] = echoRequest6
	}
	binary.BigEndian.PutUint16(msg[4:], id)
	binary.BigEndian.PutUint16(msg[6:], seq)
	copy(msg[echoHeader:], pingPayload)
	if !v6 {
		binary.BigEndian.PutUint16(msg[2:], checksum(msg))
	}
	return msg
}

// parseEchoReply reads one datagram of a ping socket (S11-PNG-2). ok is false for anything but an echo reply of
// the socket's family with code 0 and exactly the payload sent.
func parseEchoReply(v6 bool, msg []byte) (id, seq uint16, ok bool) {
	want := byte(echoReply4)
	if v6 {
		want = echoReply6
	}
	if len(msg) != echoHeader+len(pingPayload) || msg[0] != want || msg[1] != 0 ||
		!bytes.Equal(msg[echoHeader:], pingPayload) {
		return 0, 0, false
	}
	return binary.BigEndian.Uint16(msg[4:]), binary.BigEndian.Uint16(msg[6:]), true
}

// checksum is the Internet checksum (RFC 1071) of msg with its checksum field zero.
func checksum(msg []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(msg); i += 2 {
		sum += uint32(msg[i])<<8 | uint32(msg[i+1])
	}
	if len(msg)%2 == 1 {
		sum += uint32(msg[len(msg)-1]) << 8
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	return ^uint16(sum)
}
