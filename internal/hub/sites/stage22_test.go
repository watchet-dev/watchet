package sites

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

func createDNS(t *testing.T, text string, rules siteRules) (Site, error) {
	t.Helper()
	fields := testFields(t, text)
	fields["type"] = json.RawMessage(`"dns"`)
	site, _, _, err := validateSite(fields, Site{}, "", nil, true, rules)
	return site, err
}

func storedDNS() Site {
	site := validSiteDefaults()
	site.Type, site.Host, site.Name, site.CheckDomain = typeDNS, "example.com", "Mail", false
	site.DNSType, site.DNSMode, site.DNSRecords = "MX", probe.DNSExact, []string{"10 mail.example.com"}
	return site
}

func TestS22_API_1_TypeStays(t *testing.T) {
	t.Parallel()
	if _, _, _, err := validateSite(testFields(t, `{"type":"dns"}`), storedTCP(), "", nil, false, rawRules(false)); fieldCode(err, "type") != "not_allowed" {
		t.Fatalf("a TCP check became a DNS check: %v", err)
	}
	site, _, fields, err := validateSite(testFields(t, `{"type":"dns","name":"MX"}`), storedDNS(), "", nil, false, rawRules(false))
	if err != nil || site.Name != "MX" || site.DNSType != "MX" || strings.Join(fields, ",") != "name,type" {
		t.Fatalf("same type: %+v, %v, %v", site, fields, err)
	}
}

func TestS22_VAL_1_S22_VAL_6_Name(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		host    string
		private bool
		want    string
		code    string
	}{
		{" _DMARC.Example.com. ", false, "_dmarc.example.com", ""},
		{"sel_1._domainkey.example.com", false, "sel_1._domainkey.example.com", ""},
		{"bücher.example.com", false, "xn--bcher-kva.example.com", ""},
		{"", false, "", "required"},
		{"1.1.1.1", false, "", "invalid"},
		{"2606:4700:4700::1111", false, "", "invalid"},
		{"example.com:53", false, "", "invalid"},
		{"https://example.com", false, "", "invalid"},
		{"db", false, "", "not_allowed"},
		{"nas.local", false, "", "not_allowed"},
		{"api.corp.internal", false, "", "not_allowed"},
		{"srv.intranet", false, "", "not_allowed"},
		{"db", true, "db", ""},
		{"nas.local", true, "nas.local", ""},
	} {
		site, err := createDNS(t, `{"host":`+quote(tc.host)+`,"dns_type":"A","dns_records":["1.1.1.1"]}`, rawRules(tc.private))
		if fieldCode(err, "host") != tc.code || tc.code == "" && (err != nil || site.Host != tc.want || site.Name != tc.want) {
			t.Errorf("host %q private=%v: %q, %v", tc.host, tc.private, site.Host, err)
		}
	}
	if site, err := createDNS(t, `{"host":"db.internal","dns_type":"A","dns_records":["1.1.1.1"],"dns_server":"1.1.1.1"}`, rawRules(false)); err != nil || site.DNSServer != "1.1.1.1" {
		t.Errorf("an internal name at a server of the user's own: %v", err)
	}
	stored := storedDNS()
	stored.Host = "db.internal"
	if _, _, _, err := validateSite(testFields(t, `{"name":"Renamed"}`), stored, "", nil, false, rawRules(false)); err != nil {
		t.Errorf("an edit that keeps the name: %v", err)
	}
}

func TestS22_VAL_2_S22_VAL_3_Records(t *testing.T) {
	t.Parallel()
	many := make([]string, 21)
	for i := range many {
		many[i] = quote("10.0.0." + string(rune('a'+i)))
	}
	big := make([]string, 9)
	for i := range big {
		big[i] = quote(strings.Repeat(string(rune('a'+i)), 2000))
	}
	for _, tc := range []struct{ text, field, code string }{
		{`"dns_records":["1.1.1.1"]`, "dns_type", "required"},
		{`"dns_type":"SOA","dns_records":["1.1.1.1"]`, "dns_type", "invalid"},
		{`"dns_type":"a","dns_records":["1.1.1.1"]`, "dns_type", "invalid"},
		{`"dns_type":"A","dns_mode":"any","dns_records":["1.1.1.1"]`, "dns_mode", "invalid"},
		{`"dns_type":"A","dns_mode":"","dns_records":["1.1.1.1"]`, "dns_mode", "invalid"},
		{`"dns_type":"A"`, "dns_records", "required"},
		{`"dns_type":"A","dns_mode":"contains","dns_records":[]`, "dns_records", "required"},
		{`"dns_type":"A","dns_mode":"absent","dns_records":["1.1.1.1"]`, "dns_records", "not_allowed"},
		{`"dns_type":"A","dns_records":["1.1.1.1","2606:4700:4700::1111"]`, "dns_records", "invalid"},
		{`"dns_type":"CNAME","dns_records":["1.1.1.1"]`, "dns_records", "invalid"},
		{`"dns_type":"A","dns_records":"1.1.1.1"`, "dns_records", "invalid"},
		{`"dns_type":"A","dns_records":null`, "dns_records", "invalid"},
		{`"dns_type":"TXT","dns_records":[` + strings.Join(many, ",") + `]`, "dns_records", "too_long"},
		{`"dns_type":"TXT","dns_records":[` + strings.Join(big, ",") + `]`, "dns_records", "too_long"},
	} {
		if _, err := createDNS(t, `{"host":"example.com",`+tc.text+`}`, rawRules(false)); fieldCode(err, tc.field) != tc.code {
			t.Errorf("%.80s: %v, want %s %s", tc.text, err, tc.field, tc.code)
		}
	}
	site, err := createDNS(t, `{"host":"example.com","dns_type":"MX","dns_records":[" 10 Mail.Example.com. ","10 mail.example.com","bücher.example.com"]}`, rawRules(false))
	if err != nil || site.DNSMode != probe.DNSExact || !slices.Equal(site.DNSRecords, []string{"10 mail.example.com", "xn--bcher-kva.example.com"}) {
		t.Errorf("canonical records: %q, %v", site.DNSRecords, err)
	}
	site, _, _, err = validateSite(testFields(t, `{"dns_mode":"absent"}`), storedDNS(), "", nil, false, rawRules(false))
	if err != nil || len(site.DNSRecords) != 0 {
		t.Errorf("a change to absent keeps %q, %v", site.DNSRecords, err)
	}
	if _, _, _, err := validateSite(testFields(t, `{"dns_type":"A"}`), storedDNS(), "", nil, false, rawRules(false)); fieldCode(err, "dns_records") != "invalid" {
		t.Errorf("another type keeps records of the old one: %v", err)
	}
}

func TestS22_VAL_4_Server(t *testing.T) {
	t.Parallel()
	const check = `{"host":"example.com","dns_type":"A","dns_records":["1.1.1.1"],"dns_server":`
	for _, tc := range []struct {
		server, want, host string
		port               uint16
		code               string
	}{
		{"", "", "", 53, ""},
		{" NS1.Example.net. ", "ns1.example.net", "ns1.example.net", 53, ""},
		{"ns1.example.net:5353", "ns1.example.net:5353", "ns1.example.net", 5353, ""},
		{"1.1.1.1:53", "1.1.1.1", "1.1.1.1", 53, ""},
		{"2606:4700:4700::1111", "2606:4700:4700::1111", "2606:4700:4700::1111", 53, ""},
		{"[2606:4700:4700::1111]", "2606:4700:4700::1111", "2606:4700:4700::1111", 53, ""},
		{"[2606:4700:4700::1111]:5353", "[2606:4700:4700::1111]:5353", "2606:4700:4700::1111", 5353, ""},
		{"ns1.example.net:0", "", "", 0, "invalid"},
		{"ns1.example.net:99999", "", "", 0, "invalid"},
		{"https://ns1.example.net", "", "", 0, "invalid"},
		{"ns_1.example.net", "", "", 0, "invalid"},
		{"10.0.0.53", "", "", 0, "not_allowed"},
		{"127.0.0.1:5353", "", "", 0, "not_allowed"},
	} {
		site, err := createDNS(t, check+quote(tc.server)+`}`, rawRules(false))
		if fieldCode(err, "dns_server") != tc.code {
			t.Errorf("server %q: %v", tc.server, err)
			continue
		}
		if tc.code == "" && (site.DNSServer != tc.want || serverHost(site.DNSServer) != tc.host || serverPort(site.DNSServer) != tc.port) {
			t.Errorf("server %q: %q, %q, %d", tc.server, site.DNSServer, serverHost(site.DNSServer), serverPort(site.DNSServer))
		}
	}
	if _, err := createDNS(t, check+`"10.0.0.53"}`, rawRules(true)); err != nil {
		t.Errorf("a LAN server with private targets: %v", err)
	}
	rules := rawRules(false)
	rules.lookup = HostLookup{host: "ns1.example.net", addrs: []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.53")}}
	if _, err := createDNS(t, check+`"ns1.example.net:5353"}`, rules); fieldCode(err, "dns_server") != "not_allowed" {
		t.Errorf("a server name with a private address: %v", err)
	}
	for text, want := range map[string]string{
		`{"type":"dns","host":"example.com"}`:                                 "",
		`{"type":"dns","host":"example.com","dns_server":""}`:                 "",
		`{"host":"example.com","dns_server":"ns1.example.net:5353"}`:          "ns1.example.net",
		`{"type":"tcp","host":"db.example.com","port":5432}`:                  "db.example.com",
		`{"type":"dns","host":"example.com","dns_server":"ns1.example.net."}`: "ns1.example.net",
	} {
		if got, _ := targetHost(testFields(t, text)); got != want {
			t.Errorf("%s resolves %q, want %q", text, got, want)
		}
	}
}

func TestS22_VAL_5_ForeignFields(t *testing.T) {
	t.Parallel()
	const check = `{"host":"example.com","dns_type":"A","dns_records":["1.1.1.1"],`
	for field, value := range map[string]string{"port": "53", "url": `"https://example.com"`, "check_ssl": "false", "expected_status": `"200"`} {
		if _, err := createDNS(t, check+`"`+field+`":`+value+`}`, rawRules(false)); fieldCode(err, field) != "not_allowed" {
			t.Errorf("DNS check with %s: %v", field, err)
		}
	}
	for _, base := range []string{`{"url":"https://example.com"`, `{"type":"tcp","host":"example.com","port":1`, `{"type":"ping","host":"example.com"`} {
		_, _, _, err := validateSite(testFields(t, base+`,"dns_type":"A","dns_mode":"exact","dns_records":[],"dns_server":""}`), Site{}, "", nil, true, rawRules(false))
		for _, field := range dnsOnly {
			if fieldCode(err, field) != "not_allowed" {
				t.Errorf("%s with %s: %v", base, field, err)
			}
		}
	}
}

func TestS22_MIG_2_StoresDNSFields(t *testing.T) {
	t.Parallel()
	d, _ := fixtureWriter(t)
	ctx := t.Context()
	site := storedDNS()
	site.ID, site.DNSServer = "records", "ns1.example.net:5353"
	if err := d.Write(ctx, func(tx *db.Tx) error { return insertSite(ctx, tx, "one", site) }); err != nil {
		t.Fatal(err)
	}
	same := func(want Site) {
		t.Helper()
		got, err := readSite(ctx, d.Reader(), "one", "records")
		if err != nil || got.Type != typeDNS || got.Host != want.Host || got.DNSType != want.DNSType || got.DNSMode != want.DNSMode ||
			got.DNSServer != want.DNSServer || got.DNSRecords == nil || !slices.Equal(got.DNSRecords, want.DNSRecords) {
			t.Fatalf("stored %+v, %v", got, err)
		}
	}
	same(site)
	site.DNSType, site.DNSMode, site.DNSRecords, site.DNSServer = "TXT", probe.DNSAbsent, []string{}, ""
	if err := d.Write(ctx, func(tx *db.Tx) error { return updateSite(ctx, tx, "one", site) }); err != nil {
		t.Fatal(err)
	}
	same(site)
}

func TestS22_RUN_1_ChangedTargetRunsAtOnce(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		`{"name":"Renamed"}`:                                  false,
		`{"dns_records":["10 mail.example.com"]}`:             false,
		`{"dns_records":["20 other.example.com"]}`:            true,
		`{"dns_type":"NS","dns_records":["ns1.example.com"]}`: true,
		`{"dns_mode":"contains"}`:                             true,
		`{"dns_server":"1.1.1.1"}`:                            true,
		`{"host":"example.org"}`:                              true,
	} {
		stored := storedDNS()
		site, _, _, err := validateSite(testFields(t, text), stored, "", nil, false, rawRules(false))
		if err != nil || targetChanged(stored, site) != want {
			t.Errorf("%s: changed = %v, %v", text, targetChanged(stored, site), err)
		}
	}
}
