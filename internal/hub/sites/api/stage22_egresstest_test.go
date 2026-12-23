//go:build egresstest

package api_test

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// zone is a DNS server on loopback that answers every A question with its current addresses.
type zone struct {
	mu    sync.Mutex
	addrs []string
}

func (z *zone) set(addrs ...string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.addrs = addrs
}

func (z *zone) answer(query []byte) []byte {
	z.mu.Lock()
	defer z.mu.Unlock()
	var p dnsmessage.Parser
	h, err := p.Start(query)
	if err != nil {
		return nil
	}
	question, err := p.Question()
	if err != nil {
		return nil
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: h.ID, Response: true, Authoritative: true})
	_, _ = b.StartQuestions(), b.Question(question)
	_ = b.StartAnswers()
	for _, addr := range z.addrs {
		_ = b.AResource(dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET}, dnsmessage.AResource{A: netip.MustParseAddr(addr).As4()})
	}
	msg, err := b.Finish()
	if err != nil {
		return nil
	}
	return msg
}

func serveZone(t *testing.T, addrs ...string) (*zone, string) {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	z := &zone{addrs: addrs}
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = conn.WriteTo(z.answer(buf[:n]), from)
		}
	}()
	return z, apptest.SiteHost + ":" + strconv.Itoa(conn.LocalAddr().(*net.UDPAddr).Port)
}

type dnsView struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	Name       string   `json:"name"`
	DNSType    string   `json:"dns_type"`
	DNSMode    string   `json:"dns_mode"`
	DNSRecords []string `json:"dns_records"`
	DNSServer  string   `json:"dns_server"`
	LastError  string   `json:"last_error"`
}

func TestS22_RUN_1_S22_CMP_1_S22_CMP_2_RecordChangeOpensAnIncident(t *testing.T) {
	f := scenario(t)
	z, server := serveZone(t, "1.1.1.1")
	body := map[string]any{"type": "dns", "host": "www.example.com", "dns_type": "A", "dns_records": []string{"1.1.1.1"}, "dns_server": server}
	r := f.seed.Dev.Do("POST", f.root+"/test", body)
	expect(t, r, 200, "")
	var draft checkView
	if r.Decode(&draft); !draft.OK || len(f.h.Read(t, "SELECT id FROM sites")) != 0 {
		t.Fatalf("draft = %+v", draft)
	}
	body["interval_s"], body["fail_threshold"] = 30, 1
	r = f.seed.Dev.Do("POST", f.root, body)
	expect(t, r, 201, "")
	var site dnsView
	r.Decode(&site)
	if site.Type != "dns" || site.Name != "www.example.com" || site.DNSType != "A" || site.DNSMode != "exact" ||
		!slices.Equal(site.DNSRecords, []string{"1.1.1.1"}) || site.DNSServer != server {
		t.Fatalf("created %+v", site)
	}
	if check := f.checkNow(t, site.ID); !check.OK || check.Error != "" {
		t.Fatalf("matching record = %+v", check)
	}
	z.set("9.9.9.9", "10.0.0.5")
	const mismatch = "dns: expected A 1.1.1.1; got 10.0.0.5, 9.9.9.9"
	if check := f.checkNow(t, site.ID); check.OK || check.Error != mismatch {
		t.Fatalf("changed record = %+v", check)
	}
	if len(f.h.Read(t, "SELECT 1 FROM incidents WHERE source_id=? AND kind='site_down' AND state='open' AND cause=?", site.ID, mismatch)) != 1 {
		t.Fatal("no incident with the records")
	}
	r = f.spaced("PATCH", f.root+"/"+site.ID, map[string]any{"dns_mode": "contains", "dns_records": []string{"9.9.9.9"}})
	expect(t, r, 200, "")
	if check := f.checkNow(t, site.ID); !check.OK {
		t.Fatalf("new expected records = %+v", check)
	}
	if len(f.h.Read(t, "SELECT 1 FROM incidents WHERE source_id=? AND state='open'", site.ID)) != 0 {
		t.Fatal("the incident stayed open")
	}
	z.set()
	expect(t, f.spaced("PATCH", f.root+"/"+site.ID, map[string]any{"dns_mode": "absent"}), 200, "")
	if check := f.checkNow(t, site.ID); !check.OK {
		t.Fatalf("no record expected = %+v", check)
	}
}

func TestS22_RUN_1_NewRecordsAreCheckedAtOnce(t *testing.T) {
	f := scenario(t)
	_, server := serveZone(t, "9.9.9.9")
	r := f.seed.Dev.Do("POST", f.root, map[string]any{
		"type": "dns", "host": "www.example.com", "dns_type": "A", "dns_records": []string{"1.1.1.1"}, "dns_server": server,
		"interval_s": 3600, "fail_threshold": 1,
	})
	expect(t, r, 201, "")
	var site dnsView
	r.Decode(&site)
	f.advance(t, 0, func() bool { return f.status(t, site.ID) == "down" })
	expect(t, f.spaced("PATCH", f.root+"/"+site.ID, map[string]any{"dns_records": []string{"9.9.9.9"}}), 200, "")
	f.advance(t, 0, func() bool { return f.status(t, site.ID) == "up" })
}

func TestS22_API_2_PresentRecords(t *testing.T) {
	f := scenario(t)
	z, server := serveZone(t, "9.9.9.9", "1.1.1.1", "9.9.9.9")
	ask := func(body map[string]any) (records struct {
		Records []string `json:"records"`
		Omitted int      `json:"omitted"`
		Error   string   `json:"error"`
	},
	) {
		t.Helper()
		out := make(chan *apptest.Response, 1)
		go func() { out <- f.seed.Dev.Do("POST", f.root+"/dns-records", body) }()
		var r *apptest.Response
		// The scheduler spaces its starts by the fake clock.
		f.advance(t, 0, func() bool {
			select {
			case r = <-out:
				return true
			default:
				return false
			}
		})
		if r == nil {
			t.Fatal("the lookup did not answer")
		}
		expect(t, r, 200, "")
		r.Decode(&records)
		return records
	}
	body := map[string]any{"host": "www.example.com", "dns_type": "A", "dns_server": server}
	if got := ask(body); !slices.Equal(got.Records, []string{"1.1.1.1", "9.9.9.9"}) || got.Omitted != 0 || got.Error != "" {
		t.Fatalf("records = %+v", got)
	}
	many := make([]string, 25)
	for i := range many {
		many[i] = "9.9.9." + strconv.Itoa(100+i)
	}
	z.set(many...)
	if got := ask(body); len(got.Records) != 20 || got.Omitted != 5 {
		t.Fatalf("25 records = %+v", got)
	}
	z.set()
	if got := ask(body); got.Records == nil || len(got.Records) != 0 || got.Error != "" {
		t.Fatalf("no records = %+v", got)
	}
	r := f.seed.Dev.Do("POST", f.root+"/dns-records", map[string]any{"host": "1.1.1.1", "dns_type": "SOA"})
	if r.Status() != 400 || fieldCode(t, r, "host") != "invalid" || fieldCode(t, r, "dns_type") != "invalid" {
		t.Fatalf("invalid lookup: %d %s", r.Status(), r.Body())
	}
	expect(t, f.seed.Dev.Do("POST", f.root+"/dns-records", map[string]any{"host": "example.com", "dns_type": "A", "url": "x"}), 400, "bad_request")
	if len(f.h.Read(t, "SELECT id FROM sites")) != 0 {
		t.Fatal("a lookup stored a site")
	}
}

func TestS22_VAL_4_S22_VAL_6_Refusals(t *testing.T) {
	f := newScenario(t)
	for _, tc := range []struct{ host, server, field string }{
		{"example.com", "10.0.0.53", "dns_server"},
		{"example.com", "127.0.0.1:5353", "dns_server"},
		{"example.com", "169.254.169.254", "dns_server"},
		{"example.com", apptest.SiteHost, "dns_server"},
		{"example.com", hubAddress(t), "dns_server"},
		{"db", "", "host"},
		{"nas.local", "", "host"},
	} {
		body := map[string]any{"type": "dns", "host": tc.host, "dns_type": "A", "dns_records": []string{"1.1.1.1"}, "dns_server": tc.server}
		for _, path := range []string{"", "/test"} {
			r := f.spaced("POST", f.root+path, body)
			if r.Status() != 400 || fieldCode(t, r, tc.field) != "not_allowed" {
				t.Errorf("%+v%s: %d %s", tc, path, r.Status(), r.Body())
			}
		}
		if r := f.spaced("POST", f.root+"/dns-records", map[string]any{"host": tc.host, "dns_type": "A", "dns_server": tc.server}); r.Status() != 400 ||
			!strings.Contains(string(r.Body()), "not_allowed") {
			t.Errorf("records %+v: %d %s", tc, r.Status(), r.Body())
		}
	}
}
