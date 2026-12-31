package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/egress"
)

func plainName(text string) (string, bool) {
	text = strings.TrimSuffix(strings.ToLower(text), ".")
	return text, text != "" && !strings.ContainsAny(text, " \"\\")
}

func fqdn(text string) dnsmessage.Name { return dnsmessage.MustNewName(text + ".") }

type dnsReply func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader)

func aliasOf(owner, target string) dnsReply {
	return func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) {
		h.Name = fqdn(owner)
		_ = b.CNAMEResource(h, dnsmessage.CNAMEResource{CNAME: fqdn(target)})
	}
}

func address(owner, ip string) dnsReply {
	return func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) {
		h.Name = fqdn(owner)
		_ = b.AResource(h, dnsmessage.AResource{A: netip.MustParseAddr(ip).As4()})
	}
}

// dnsAnswer builds the answer to a query as a server would.
func dnsAnswer(query []byte, h dnsmessage.Header, replies ...dnsReply) []byte {
	var p dnsmessage.Parser
	asked, err := p.Start(query)
	if err != nil {
		panic(err)
	}
	question, err := p.Question()
	if err != nil {
		panic(err)
	}
	h.ID, h.Response = asked.ID, true
	b := dnsmessage.NewBuilder(nil, h)
	_ = b.StartQuestions()
	_ = b.Question(question)
	_ = b.StartAnswers()
	for _, reply := range replies {
		reply(&b, dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET, TTL: 60})
	}
	msg, err := b.Finish()
	if err != nil {
		panic(err)
	}
	return msg
}

var recursive = dnsmessage.Header{RecursionAvailable: true}

// dnsServer answers over UDP and TCP on one loopback port; a nil answer is not sent.
func dnsServer(t *testing.T, answer func(network string, query []byte) [][]byte) netip.AddrPort {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().(*net.TCPAddr).AddrPort()
	packets, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(addr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = listener.Close(), packets.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := packets.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			for _, msg := range answer("udp", buf[:n]) {
				_, _ = packets.WriteToUDPAddrPort(msg, from)
			}
		}
	}()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var size [2]byte
			_, _ = io.ReadFull(conn, size[:])
			query := make([]byte, binary.BigEndian.Uint16(size[:]))
			_, _ = io.ReadFull(conn, query)
			for _, msg := range answer("tcp", query) {
				_, _ = conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(msg))), msg...))
			}
			_ = conn.Close()
		}
	}()
	return addr
}

type fakeDNS struct {
	fakeNet
	servers []netip.AddrPort
	private bool
	refuse  error
	hub     atomic.Int32
	lookup  func() ([]netip.Addr, error)
}

func (f *fakeDNS) Resolvers() []netip.AddrPort                        { return f.servers }
func (f *fakeDNS) AllowPrivate(context.Context, string) (bool, error) { return f.private, nil }

func (f *fakeDNS) HubDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	f.hub.Add(1)
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func (f *fakeDNS) DialWorkspace(ctx context.Context, _, network, address string) (net.Conn, error) {
	if f.refuse != nil {
		return nil, f.refuse
	}
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func always(h dnsmessage.Header, replies ...dnsReply) func(string, []byte) [][]byte {
	return func(_ string, query []byte) [][]byte { return [][]byte{dnsAnswer(query, h, replies...)} }
}

func publicName(name string) bool {
	return strings.Contains(name, ".") && !strings.HasSuffix(name, ".internal")
}

func checkDNS(t *testing.T, network *fakeDNS, target DNSTarget) Result {
	t.Helper()
	if target.Name == "" {
		target.Name = "www.example.com"
	}
	if target.Type == "" {
		target.Type = "A"
	}
	if target.Mode == "" {
		target.Mode = DNSExact
	}
	if target.Timeout == 0 {
		target.Timeout = 20 * time.Second
	}
	target.Public = publicName
	result := NewDNS(clock.Real(), network).Check(t.Context(), target)
	if result.OK != (result.Error == "") || len([]rune(result.Error)) > 500 {
		t.Fatalf("result = %+v", result)
	}
	return result
}

func TestS22_VAL_3_CanonicalRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, text, want string }{
		{"A", " 1.1.1.1 ", "1.1.1.1"},
		{"A", "2606:4700:4700::1111", ""},
		{"A", "1.1.1", ""},
		{"AAAA", "2606:4700:4700:0::1111", "2606:4700:4700::1111"},
		{"AAAA", "1.1.1.1", ""},
		{"AAAA", "fe80::1%eth0", ""},
		{"CNAME", "Shop.Example.NET.", "shop.example.net"},
		{"NS", "two names", ""},
		{"MX", "10  Mail.example.com.", "10 mail.example.com"},
		{"MX", "mail.example.com", "mail.example.com"},
		{"MX", "0 .", "0 ."},
		{"MX", ".", ""},
		{"MX", "70000 mail.example.com", ""},
		{"MX", "10 mail.example.com x", ""},
		{"TXT", "v=spf1 -all", "v=spf1 -all"},
		{"TXT", `"v=DKIM1; p=AB" "CD"`, "v=DKIM1; p=ABCD"},
		{"TXT", `"say \"hi\" \\ \195\169"`, `say "hi" \ é`},
		{"TXT", `""`, `""`},
		{"TXT", `" padded "`, `" padded "`},
		{"TXT", `"\"quoted\""`, `"\"quoted\""`},
		{"TXT", `"line\010\255"`, `"line\010\255"`},
		{"TXT", `"open`, ""},
		{"TXT", `"a" b`, ""},
		{"TXT", `"\999"`, ""},
		{"TXT", strings.Repeat("a", 2049), ""},
		{"CAA", `0 Issue "letsencrypt.org"`, `0 issue "letsencrypt.org"`},
		{"CAA", `128 issue letsencrypt.org; validationmethods=dns-01`, `128 issue "letsencrypt.org; validationmethods=dns-01"`},
		{"CAA", `256 issue "x"`, ""},
		{"CAA", `0 issue`, ""},
		{"CAA", `0 is-sue "x"`, ""},
		{"SOA", "x", ""},
	} {
		got, ok := ParseRecord(tc.kind, tc.text, plainName)
		if ok != (tc.want != "") || ok && got != tc.want {
			t.Errorf("%s %q = %q, %v; want %q", tc.kind, tc.text, got, ok, tc.want)
			continue
		}
		if again, ok := ParseRecord(tc.kind, got, plainName); tc.want != "" && (!ok || again != got) {
			t.Errorf("%s %q is not stable: %q", tc.kind, got, again)
		}
	}
}

func TestS22_CMP_1_S22_CMP_2_Compare(t *testing.T) {
	t.Parallel()
	list := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(text, "|")
	}
	key := "v=DKIM1; k=rsa; p=MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA"
	for _, tc := range []struct{ kind, mode, expected, received, want string }{
		{"A", DNSExact, "1.1.1.1|9.9.9.9", "9.9.9.9|1.1.1.1", ""},
		{"A", DNSExact, "1.1.1.1", "9.9.9.9", "dns: expected A 1.1.1.1; got 9.9.9.9"},
		{"A", DNSExact, "1.1.1.1", "", "dns: expected A 1.1.1.1; got no record"},
		{"A", DNSExact, "1.1.1.1", "1.1.1.1|9.9.9.9", "dns: expected A 1.1.1.1; got 9.9.9.9, 1.1.1.1"},
		{"TXT", DNSContains, "b", "a|b|c", ""},
		{"TXT", DNSContains, "b|x", "a|b|c", "dns: expected TXT x, b; got a, c, b"},
		{"A", DNSContains, "4|5|6|7", "1|2|3|4|5|6", "dns: expected A 7, 4, 5 +1 more; got 1, 2, 3 +3 more"},
		{"CAA", DNSAbsent, "", "", ""},
		{"NS", DNSAbsent, "", "a.example.net", "dns: expected no NS record; got a.example.net"},
		{"MX", DNSExact, "mail.example.com", "10 mail.example.com|20 mail.example.com", ""},
		{"MX", DNSExact, "10 mail.example.com", "20 mail.example.com", "dns: expected MX 10 mail.example.com; got 20 mail.example.com"},
		{"MX", DNSExact, "mail.example.com", "10 xmail.example.com", "dns: expected MX mail.example.com; got 10 xmail.example.com"},
		{
			"TXT", DNSExact, key + "old1IDAQAB", key + "new2IDAQAB",
			"dns: expected TXT v=DKIM1; k=rsa; p=MIIBIjANBgkq…AOCAQ8AMIIBCgKCAQEAold1IDAQAB; got v=DKIM1; k=rsa; p=MIIBIjANBgkq…AOCAQ8AMIIBCgKCAQEAnew2IDAQAB",
		},
	} {
		if got := compareRecords(tc.kind, tc.mode, list(tc.expected), list(tc.received), false); got != tc.want {
			t.Errorf("%s %s %q against %q:\n%s\nwant\n%s", tc.kind, tc.mode, tc.received, tc.expected, got, tc.want)
		}
	}
	long := make([]string, 20)
	for i := range long {
		long[i] = strings.Repeat("я", 200+i)
	}
	if got := compareRecords("TXT", DNSExact, long, []string{strings.Repeat("x", 2000), strings.Repeat("y", 2000)}, false); len([]rune(got)) > 500 {
		t.Errorf("error of %d characters", len([]rune(got)))
	}
}

func TestS22_SEC_1_PrivateAddressesStayHidden(t *testing.T) {
	t.Parallel()
	server := dnsServer(t, always(recursive, address("www.example.com", "10.0.0.5"), address("www.example.com", "1.1.1.1")))
	network := &fakeDNS{servers: []netip.AddrPort{server}}
	if got := checkDNS(t, network, DNSTarget{Records: []string{"9.9.9.9"}}); got.Error != "dns: expected A 9.9.9.9; got 1.1.1.1, private address" {
		t.Errorf("hub resolver: %q", got.Error)
	}
	if got := checkDNS(t, network, DNSTarget{Records: []string{"10.0.0.5", "1.1.1.1"}}); !got.OK {
		t.Errorf("an expected private address: %q", got.Error)
	}
	all := func(string) bool { return true }
	target := DNSTarget{Name: "www.example.com", Type: "A", Public: publicName, Timeout: 20 * time.Second}
	if got := NewDNS(clock.Real(), network).Records(t.Context(), target, all); !slices.Equal(got.Records, []string{"1.1.1.1"}) || got.Omitted != 1 {
		t.Errorf("present records: %+v", got)
	}
	network.private = true
	if got := checkDNS(t, network, DNSTarget{Records: []string{"9.9.9.9"}}); got.Error != "dns: expected A 9.9.9.9; got 1.1.1.1, 10.0.0.5" {
		t.Errorf("private targets on: %q", got.Error)
	}
	network.private, network.addrs = false, []netip.Addr{server.Addr()}
	if got := checkDNS(t, network, DNSTarget{Records: []string{"9.9.9.9"}, Server: "ns.example.net", Port: server.Port()}); !strings.HasSuffix(got.Error, "got 1.1.1.1, 10.0.0.5") {
		t.Errorf("own server: %q", got.Error)
	}
}

func TestS22_VAL_6_InternalNameAtRun(t *testing.T) {
	t.Parallel()
	network := &fakeDNS{servers: []netip.AddrPort{dnsServer(t, always(recursive, address("db", "10.0.0.5")))}}
	target := DNSTarget{Name: "db", Records: []string{"10.0.0.5"}}
	if got := checkDNS(t, network, target); got.Error != "egress: address not allowed" || network.hub.Load() != 0 {
		t.Errorf("private targets off: %q", got.Error)
	}
	network.private = true
	if got := checkDNS(t, network, target); !got.OK {
		t.Errorf("private targets on: %q", got.Error)
	}
}

func TestS22_VAL_6_S22_SEC_1_AliasToInternalName(t *testing.T) {
	t.Parallel()
	note := func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) {
		h.Name = fqdn("vault.corp.internal")
		_ = b.TXTResource(h, dnsmessage.TXTResource{TXT: []string{"internal only"}})
	}
	server := dnsServer(t, always(recursive, aliasOf("www.example.com", "vault.example.net"), aliasOf("vault.example.net", "vault.corp.internal"), note))
	network := &fakeDNS{servers: []netip.AddrPort{server}}
	target := DNSTarget{Type: "TXT", Records: []string{"internal only"}}
	for _, mode := range []string{DNSExact, DNSContains, DNSAbsent} {
		target.Mode = mode
		if got := checkDNS(t, network, target); got.OK || got.Error != "egress: address not allowed" {
			t.Errorf("%s with private targets off: %+v", mode, got)
		}
	}
	target.Mode = DNSExact
	alias := DNSTarget{Type: "CNAME", Records: []string{"vault.example.net"}}
	if got := checkDNS(t, network, alias); !got.OK {
		t.Errorf("the alias itself: %q", got.Error)
	}
	network.private = true
	if got := checkDNS(t, network, target); !got.OK {
		t.Errorf("private targets on: %q", got.Error)
	}
	network.private, network.addrs = false, []netip.Addr{server.Addr()}
	target.Server, target.Port = "ns.example.net", server.Port()
	if got := checkDNS(t, network, target); !got.OK {
		t.Errorf("own server: %q", got.Error)
	}
}

func TestS22_QRY_1_OwnServer(t *testing.T) {
	t.Parallel()
	server := dnsServer(t, always(recursive, address("www.example.com", "1.1.1.1")))
	target := DNSTarget{Records: []string{"1.1.1.1"}, Server: "ns.example.net", Port: server.Port()}
	network := &fakeDNS{fakeNet: fakeNet{addrs: []netip.Addr{server.Addr()}}}
	if got := checkDNS(t, network, target); !got.OK || network.hub.Load() != 0 {
		t.Errorf("own server: %q", got.Error)
	}
	for _, tc := range []struct {
		network *fakeDNS
		want    string
	}{
		{&fakeDNS{fakeNet: fakeNet{resolve: &net.DNSError{IsNotFound: true}}}, "dns: server not found"},
		{&fakeDNS{fakeNet: fakeNet{resolve: egress.ErrNotAllowed}}, "egress: address not allowed"},
		{&fakeDNS{fakeNet: fakeNet{addrs: []netip.Addr{server.Addr()}}, refuse: egress.ErrNotAllowed}, "egress: address not allowed"},
		{&fakeDNS{fakeNet: fakeNet{resolve: egress.ErrAddressesUnknown}}, AddressesUnknown},
	} {
		if got := checkDNS(t, tc.network, target); got.Error != tc.want {
			t.Errorf("%q, want %q", got.Error, tc.want)
		}
	}
}

func TestS22_QRY_2_RetryAndTCP(t *testing.T) {
	t.Parallel()
	good := address("www.example.com", "1.1.1.1")
	var asked atomic.Int32
	lossy := dnsServer(t, func(_ string, query []byte) [][]byte {
		if asked.Add(1) < 3 {
			return nil
		}
		return [][]byte{dnsAnswer(query, recursive, good)}
	})
	if got := checkDNS(t, &fakeDNS{servers: []netip.AddrPort{lossy}}, DNSTarget{Records: []string{"1.1.1.1"}, Timeout: 6 * time.Second}); !got.OK {
		t.Errorf("two lost queries: %q", got.Error)
	}
	var refusals atomic.Int32
	broken := dnsServer(t, func(_ string, query []byte) [][]byte {
		refusals.Add(1)
		return [][]byte{dnsAnswer(query, dnsmessage.Header{RCode: dnsmessage.RCodeServerFailure})}
	})
	working := dnsServer(t, always(recursive, good))
	if got := checkDNS(t, &fakeDNS{servers: []netip.AddrPort{broken, working}}, DNSTarget{Records: []string{"1.1.1.1"}}); !got.OK || refusals.Load() != 1 {
		t.Errorf("second server: %q after %d errors", got.Error, refusals.Load())
	}
	silent := dnsServer(t, func(string, []byte) [][]byte { return nil })
	if got := checkDNS(t, &fakeDNS{servers: []netip.AddrPort{silent}}, DNSTarget{Records: []string{"1.1.1.1"}, Timeout: time.Second}); got.Error != "timeout" {
		t.Errorf("silent server: %q", got.Error)
	}
	big := dnsServer(t, func(network string, query []byte) [][]byte {
		if network == "udp" {
			return [][]byte{dnsAnswer(query, dnsmessage.Header{RecursionAvailable: true, Truncated: true})}
		}
		return [][]byte{dnsAnswer(query, recursive, good)}
	})
	if got := checkDNS(t, &fakeDNS{servers: []netip.AddrPort{big}}, DNSTarget{Records: []string{"1.1.1.1"}}); !got.OK {
		t.Errorf("truncated answer: %q", got.Error)
	}
}

func TestS22_QRY_3_ForeignAnswers(t *testing.T) {
	t.Parallel()
	server := dnsServer(t, func(_ string, query []byte) [][]byte {
		otherID := dnsAnswer(query, recursive, address("www.example.com", "9.9.9.9"))
		otherID[0] ^= 0xff
		q, err := newDNSQuery("other.example.com", "A")
		if err != nil {
			return nil
		}
		copy(q.message[2:4], query[:2])
		return [][]byte{
			[]byte("junk"), query, otherID, dnsAnswer(q.message[2:], recursive, address("other.example.com", "9.9.9.9")),
			dnsAnswer(query, recursive, address("WWW.example.COM", "1.1.1.1")),
		}
	})
	if got := checkDNS(t, &fakeDNS{servers: []netip.AddrPort{server}}, DNSTarget{Records: []string{"1.1.1.1"}}); !got.OK {
		t.Errorf("answer after foreign messages: %q", got.Error)
	}
}

func TestS22_QRY_4_S22_QRY_5_Answers(t *testing.T) {
	t.Parallel()
	const name = "www.example.com"
	authoritative := dnsmessage.Header{Authoritative: true}
	unknown := func(data string) dnsReply {
		return func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) {
			h.Name = fqdn(name)
			_ = b.UnknownResource(h, dnsmessage.UnknownResource{Type: typeCAA, Data: []byte(data)})
		}
	}
	text := func(parts ...string) dnsReply {
		return func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) {
			_ = b.TXTResource(h, dnsmessage.TXTResource{TXT: parts})
		}
	}
	for label, tc := range map[string]struct {
		kind    string
		header  dnsmessage.Header
		replies []dnsReply
		want    []string
		err     error
	}{
		"repeats":       {"A", recursive, []dnsReply{address(name, "9.9.9.9"), address(name, "1.1.1.1"), address(name, "9.9.9.9")}, []string{"1.1.1.1", "9.9.9.9"}, nil},
		"alias chain":   {"A", recursive, []dnsReply{address("edge.example.net", "1.1.1.1"), aliasOf(name, "Shop.example.net"), aliasOf("shop.example.net", "edge.example.net")}, []string{"1.1.1.1"}, nil},
		"alias loop":    {"A", recursive, []dnsReply{aliasOf(name, "a.example.net"), aliasOf("a.example.net", name)}, nil, nil},
		"cname only":    {"CNAME", recursive, []dnsReply{aliasOf(name, "Shop.example.net"), aliasOf("shop.example.net", "edge.example.net")}, []string{"shop.example.net"}, nil},
		"stray owner":   {"A", recursive, []dnsReply{address("evil.example.org", "9.9.9.9")}, nil, nil},
		"no name":       {"A", dnsmessage.Header{RecursionAvailable: true, RCode: dnsmessage.RCodeNameError}, nil, nil, nil},
		"no record":     {"A", authoritative, nil, nil, nil},
		"servfail":      {"A", dnsmessage.Header{RCode: dnsmessage.RCodeServerFailure}, nil, nil, dnsFailed},
		"refused":       {"A", dnsmessage.Header{RCode: dnsmessage.RCodeRefused}, nil, nil, dnsRefused},
		"referral":      {"A", dnsmessage.Header{}, nil, nil, dnsFailed},
		"foreign alias": {"A", authoritative, []dnsReply{aliasOf(name, "shop.example.net")}, nil, dnsAlias},
		"txt parts":     {"TXT", recursive, []dnsReply{text("v=DKIM1; ", "p=AB"), text("bell\a")}, []string{`"bell\007"`, "v=DKIM1; p=AB"}, nil},
		"caa":           {"CAA", recursive, []dnsReply{unknown("\x00\x05Issueletsencrypt.org")}, []string{`0 issue "letsencrypt.org"`}, nil},
		"broken caa":    {"CAA", recursive, []dnsReply{unknown("\x00\x20issue")}, nil, dnsFailed},
	} {
		q, err := newDNSQuery(name, tc.kind)
		if err != nil {
			t.Fatal(err)
		}
		got, err := q.parse(dnsAnswer(q.message[2:], tc.header, tc.replies...))
		if !errors.Is(err, tc.err) || !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, %v; want %q, %v", label, got, err, tc.want, tc.err)
		}
	}
}

func FuzzDNSAnswer(f *testing.F) {
	for kind := range recordTypes {
		q, err := newDNSQuery("www.example.com", kind)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(kind, dnsAnswer(q.message[2:], recursive, aliasOf("www.example.com", "a.example.net"), address("a.example.net", "1.1.1.1"))[12:])
	}
	f.Fuzz(func(t *testing.T, kind string, body []byte) {
		if !ValidRecordType(kind) {
			return
		}
		q, err := newDNSQuery("www.example.com", kind)
		if err != nil {
			t.Fatal(err)
		}
		msg := append([]byte{q.message[2], q.message[3], 0x80, 0x80, 0, 1, 0, 2, 0, 0, 0, 0}, body...)
		records, err := q.parse(msg)
		for _, record := range records {
			if !printable(record) {
				t.Fatalf("unprintable record %q, %v", record, err)
			}
		}
	})
}
