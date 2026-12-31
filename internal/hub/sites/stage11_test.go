package sites

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

// guard is an egress guard that knows the hub's addresses, so it allows public ones.
var guard = sync.OnceValue(func() *egress.Service {
	g := egress.New(nil, func() (string, string) { return "", "" })
	if err := g.RefreshAddresses(context.Background()); err != nil {
		panic(err)
	}
	return g
})

func rawRules(private bool) siteRules {
	return siteRules{
		now: time.Unix(1, 0), allow: guard().Allows, policy: egress.Policy{AllowPrivate: private},
		ping: func() bool { return true },
	}
}

func fieldCode(err error, name string) string {
	var invalid *httpx.Error
	if !errors.As(err, &invalid) {
		return ""
	}
	return invalid.Fields[name].Code
}

func storedTCP() Site {
	site := validSiteDefaults()
	port := 5432
	site.Type, site.Host, site.Port, site.Name, site.CheckDomain = typeTCP, "db.example.test", &port, "Database", false
	return site
}

func TestS11_API_1_TypeDefaultsAndStays(t *testing.T) {
	t.Parallel()
	site, _, _, err := validateSite(testFields(t, `{"url":"https://example.test"}`), Site{}, "", nil, true, rawRules(false))
	if err != nil || site.Type != typeHTTP || site.Host != "" || site.Port != nil {
		t.Fatalf("default type: %+v, %v", site, err)
	}
	_, _, _, err = validateSite(testFields(t, `{"type":"udp","host":"db.example.test"}`), Site{}, "", nil, true, rawRules(false))
	if fieldCode(err, "type") != "invalid" {
		t.Fatalf("unknown type: %v", err)
	}
	for _, text := range []string{`{"type":"http"}`, `{"type":"ping"}`} {
		_, _, _, err = validateSite(testFields(t, text), storedTCP(), "", nil, false, rawRules(false))
		if fieldCode(err, "type") != "not_allowed" {
			t.Fatalf("type change %s: %v", text, err)
		}
	}
	site, _, fields, err := validateSite(testFields(t, `{"type":"tcp","port":5433}`), storedTCP(), "", nil, false, rawRules(false))
	if err != nil || site.Type != typeTCP || *site.Port != 5433 || site.Host != "db.example.test" || strings.Join(fields, ",") != "port,type" {
		t.Fatalf("same type: %+v, %v, %v", site, fields, err)
	}
}

func TestS11_VAL_1_Host(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ host, want, code string }{
		{"  DB.Example.TEST. ", "db.example.test", ""},
		{"bücher.example.test", "xn--bcher-kva.example.test", ""},
		{"пример.испытание", "xn--e1afmkfd.xn--80akhbyknj4f", ""},
		{"[2606:4700:4700::1111]", "2606:4700:4700::1111", ""},
		{"2606:4700:4700:0::1111", "2606:4700:4700::1111", ""},
		{"::ffff:1.1.1.1", "1.1.1.1", ""},
		{"", "", "required"},
		{"   ", "", "required"},
		{"https://example.test", "", "invalid"},
		{"user@example.test", "", "invalid"},
		{"example.test/path", "", "invalid"},
		{"example.test:22", "", "invalid"},
		{"example.test?x", "", "invalid"},
		{"a b.example.test", "", "invalid"},
		{"-bad.example.test", "", "invalid"},
		{"double..example.test", "", "invalid"},
		{"fe80::1%eth0", "", "invalid"},
		{"[1.1.1.1]", "", "invalid"},
		{"[2606:4700:4700::1111]:22", "", "invalid"},
		{strings.Repeat("a", 64) + ".example.test", "", "invalid"},
		{strings.Repeat("abcdefgh.", 30) + "test", "", "invalid"},
		{strings.Repeat("ü", 600), "", "invalid"},
	} {
		for _, kind := range []string{typeTCP, typePing} {
			text := `{"type":"` + kind + `","host":` + quote(tc.host)
			if kind == typeTCP {
				text += `,"port":22`
			}
			site, _, _, err := validateSite(testFields(t, text+"}"), Site{}, "", nil, true, rawRules(false))
			if got := fieldCode(err, "host"); got != tc.code {
				t.Errorf("%s host %q: code %q, want %q (%v)", kind, tc.host, got, tc.code, err)
				continue
			}
			if tc.code == "" && (err != nil || site.Host != tc.want || site.Name != tc.want || site.URL != "") {
				t.Errorf("%s host %q: %+v, %v", kind, tc.host, site, err)
			}
		}
	}
}

func quote(text string) string {
	return `"` + strings.ReplaceAll(text, `"`, `\"`) + `"`
}

func TestS11_VAL_2_Port(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ text, field, code string }{
		{`{"type":"tcp","host":"db.example.test"}`, "port", "required"},
		{`{"type":"tcp","host":"db.example.test","port":0}`, "port", "out_of_range"},
		{`{"type":"tcp","host":"db.example.test","port":65536}`, "port", "out_of_range"},
		{`{"type":"tcp","host":"db.example.test","port":"22"}`, "port", "invalid"},
		{`{"type":"tcp","host":"db.example.test","port":null}`, "port", "invalid"},
		{`{"type":"ping","host":"db.example.test","port":22}`, "port", "not_allowed"},
		{`{"url":"https://example.test","host":"db.example.test"}`, "host", "not_allowed"},
		{`{"url":"https://example.test","port":443}`, "port", "not_allowed"},
	} {
		_, _, _, err := validateSite(testFields(t, tc.text), Site{}, "", nil, true, rawRules(false))
		if got := fieldCode(err, tc.field); got != tc.code {
			t.Errorf("%s: %s code %q, want %q", tc.text, tc.field, got, tc.code)
		}
	}
	site, _, _, err := validateSite(testFields(t, `{"type":"tcp","host":"db.example.test","port":65535}`), Site{}, "", nil, true, rawRules(false))
	if err != nil || site.Port == nil || *site.Port != 65535 {
		t.Fatalf("highest port: %+v, %v", site, err)
	}
	site, _, _, err = validateSite(testFields(t, `{"type":"ping","host":"db.example.test"}`), Site{}, "", nil, true, rawRules(false))
	if err != nil || site.Port != nil {
		t.Fatalf("ping: %+v, %v", site, err)
	}
}

func TestS11_VAL_3_HTTPFieldsRefused(t *testing.T) {
	t.Parallel()
	values := map[string]string{
		"url": `"https://example.test"`, "method": `"GET"`, "body": `""`, "headers": `{}`, "expected_status": `"200"`,
		"keyword": `"ok"`, "keyword_mode": `"contains"`, "conditions": `[]`, "follow_redirects": `true`, "tls_skip_verify": `false`,
		"check_ssl": `false`, "check_domain": `false`,
	}
	for _, name := range httpOnly {
		for _, kind := range []string{typeTCP, typePing} {
			text := `{"type":"` + kind + `","host":"db.example.test","` + name + `":` + values[name]
			if kind == typeTCP {
				text += `,"port":22`
			}
			_, _, _, err := validateSite(testFields(t, text+"}"), Site{}, "", nil, true, rawRules(false))
			if fieldCode(err, name) != "not_allowed" {
				t.Errorf("%s accepted %s: %v", kind, name, err)
			}
			_, _, _, err = validateSite(testFields(t, `{"`+name+`":`+values[name]+`}`), storedTCP(), "", nil, false, rawRules(false))
			if fieldCode(err, name) != "not_allowed" {
				t.Errorf("tcp edit accepted %s: %v", name, err)
			}
		}
	}
	text := `{"type":"tcp","host":"db.example.test","port":22,"name":" SSH ","interval_s":30,"timeout_ms":5000,
 "fail_threshold":3,"latency_threshold_ms":200,"tags":["infra"]}`
	site, headers, _, err := validateSite(testFields(t, text), Site{}, "", nil, true, rawRules(false))
	if err != nil || site.Name != "SSH" || site.IntervalS != 30 || site.TimeoutMS != 5000 || site.FailThreshold != 3 ||
		site.LatencyThresholdMS != 200 || len(site.Tags) != 1 || headers != nil || site.CheckSSL || site.URL != "" ||
		site.Method != "GET" || site.Body != "" || site.Keyword != "" || site.InsecureTLS || site.CheckDomain {
		t.Fatalf("shared settings: %+v, %v", site, err)
	}
	_, _, _, err = validateSite(testFields(t, `{"type":"tcp","host":"db.example.test","port":22,"interval_s":10,"timeout_ms":60000}`),
		Site{}, "", nil, true, rawRules(false))
	if fieldCode(err, "interval_s") != "out_of_range" || fieldCode(err, "timeout_ms") != "out_of_range" {
		t.Fatalf("shared limits: %v", err)
	}
}

func TestS11_VAL_4_SaveTimeGuard(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		host             string
		private, allowed bool
	}{
		{"1.1.1.1", false, true},
		{"10.0.0.1", false, false},
		{"10.0.0.1", true, true},
		{"100.64.0.1", false, false},
		{"100.64.0.1", true, true},
		{"169.254.169.254", false, false},
		{"192.0.2.1", false, false},
		{"::ffff:10.0.0.1", false, false},
		{"64:ff9b::a00:1", false, false},
		{"127.0.0.1", false, false},
		{"127.0.0.1", true, false},
		{"::1", true, false},
		{"0.0.0.0", true, false},
		{"255.255.255.255", true, false},
		{"224.0.0.1", true, false},
	} {
		for _, kind := range []string{typeTCP, typePing} {
			text := `{"type":"` + kind + `","host":"` + tc.host + `"`
			if kind == typeTCP {
				text += `,"port":22`
			}
			_, _, _, err := validateSite(testFields(t, text+"}"), Site{}, "", nil, true, rawRules(tc.private))
			if refused := fieldCode(err, "host") == "not_allowed"; refused == tc.allowed || tc.allowed && err != nil {
				t.Errorf("%s %s with private=%v: %v", kind, tc.host, tc.private, err)
			}
		}
	}
	text := testFields(t, `{"type":"tcp","host":"DB.example.test","port":22}`)
	mixed := HostLookup{host: "db.example.test", addrs: []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.5")}}
	for _, tc := range []struct {
		lookup  HostLookup
		private bool
		code    string
	}{
		{mixed, false, "not_allowed"},
		{mixed, true, ""},
		{HostLookup{host: "db.example.test", addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}}, true, "not_allowed"},
		{HostLookup{host: "db.example.test"}, false, ""},
		{HostLookup{host: "other.example.test", addrs: mixed.addrs}, false, ""},
	} {
		rules := rawRules(tc.private)
		rules.lookup = tc.lookup
		if _, _, _, err := validateSite(text, Site{}, "", nil, true, rules); fieldCode(err, "host") != tc.code {
			t.Errorf("lookup %+v private=%v: %v", tc.lookup, tc.private, err)
		}
	}
	// An edit checks the stored literal again with the current policy, as an edit of an HTTP URL does.
	stored := storedTCP()
	stored.Host = "10.0.0.1"
	if _, _, _, err := validateSite(testFields(t, `{"name":"Renamed"}`), stored, "", nil, false, rawRules(false)); fieldCode(err, "host") != "not_allowed" {
		t.Fatalf("stored private literal: %v", err)
	}
}

func TestS11_VAL_5_PingUnavailable(t *testing.T) {
	t.Parallel()
	for _, ping := range []func() bool{nil, func() bool { return false }} {
		rules := rawRules(false)
		rules.ping = ping
		_, _, _, err := validateSite(testFields(t, `{"type":"ping","host":"router.example.test"}`), Site{}, "", nil, true, rules)
		if fieldCode(err, "type") != "ping_unavailable" {
			t.Fatalf("ping without sockets: %v", err)
		}
		stored := validSiteDefaults()
		stored.Type, stored.Host, stored.Name = typePing, "router.example.test", "Router"
		if _, _, _, err := validateSite(testFields(t, `{"name":"Gateway"}`), stored, "", nil, false, rules); err != nil {
			t.Fatalf("an existing ping check stays editable: %v", err)
		}
		if _, _, _, err := validateSite(testFields(t, `{"type":"tcp","host":"db.example.test","port":1}`), Site{}, "", nil, true, rules); err != nil {
			t.Fatalf("TCP without ping sockets: %v", err)
		}
	}
}

func TestS11_VAL_1_Punycode(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"bücher": "xn--bcher-kva", "münchen": "xn--mnchen-3ya", "пример": "xn--e1afmkfd", "例え.テスト": "xn--r8jz45g.xn--zckzah",
		"ü": "xn--tda", "aé": "xn--a-bga", "plain-ascii": "plain-ascii",
	} {
		if got, ok := toASCII(in); !ok || got != want {
			t.Errorf("toASCII(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := toASCII("bad\xffutf8"); ok {
		t.Fatal("invalid UTF-8 converted")
	}
}

func TestS11_API_2_FilterMatchesHost(t *testing.T) {
	t.Parallel()
	site := Site{ID: "a", Name: "Database", Type: typeTCP, Host: "db.example.test"}
	if !(SiteFilter{Query: "db.example"}).accepts(site) || (SiteFilter{Query: "other"}).accepts(site) {
		t.Fatal("the filter does not match the host")
	}
}

func TestS11_PNG_3_UnavailableIsUncounted(t *testing.T) {
	t.Parallel()
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		site := validSiteDefaults()
		site.ID, site.Name, site.Type, site.Host, site.FailThreshold = "pinger", "Router", typePing, "router.example.test", 1
		site.CheckDomain = false
		return insertSite(ctx, tx, "one", site)
	}); err != nil {
		t.Fatal(err)
	}
	var wait []<-chan resultCompletion
	for _, res := range []probe.Result{
		{StartMS: 3600000, OK: true, LatencyMS: 3},
		{StartMS: 3601000, LatencyMS: 1, Error: probe.PingUnavailable},
		{StartMS: 3602000, LatencyMS: 1, Error: probe.PingIPv6Unavailable},
	} {
		done, err := writer.add(ctx, resultInput{workspace: "one", id: "pinger", rev: 1, http: res})
		if err != nil {
			t.Fatal(err)
		}
		wait = append(wait, done)
	}
	if err := writer.batch.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{applied, storedUncounted, storedUncounted} {
		if got := <-wait[i]; got.err != nil || got.outcome.disposition != want {
			t.Fatalf("result %d: %+v", i, got)
		}
	}
	site, err := readSite(ctx, d.Reader(), "one", "pinger")
	if err != nil || site.Status != up || site.ConsecutiveFails != 0 || site.LastError != probe.PingIPv6Unavailable ||
		site.LastCountedMS == nil || *site.LastCountedMS != 3600000 {
		t.Fatalf("state after an unavailable ping: %+v, %v", site.State, err)
	}
	checks, err := readChecks(ctx, d.Reader(), "one", "pinger", 0, 3700000)
	if err != nil || len(checks) != 3 || checks[1].Trigger != triggerUncounted || checks[1].Error != probe.PingUnavailable ||
		checks[2].Trigger != triggerUncounted || checks[2].Error != probe.PingIPv6Unavailable {
		t.Fatalf("stored checks: %+v, %v", checks, err)
	}
}

func TestS11_VAL_3_EmptyNameWaitsForTarget(t *testing.T) {
	t.Parallel()
	// An empty name on create becomes the target, so a refused target is the only error to fix.
	for _, text := range []string{
		`{"type":"tcp","host":"127.0.0.1","port":443}`,
		`{"type":"ping","host":"http://example.com/path"}`,
		`{"url":"http://127.0.0.1/"}`,
	} {
		_, _, _, err := validateSite(testFields(t, text), Site{}, "", nil, true, rawRules(false))
		if err == nil || fieldCode(err, "name") != "" {
			t.Errorf("%s: %v", text, err)
		}
	}
	if _, _, _, err := validateSite(testFields(t, `{"name":" "}`), storedTCP(), "", nil, false, rawRules(false)); fieldCode(err, "name") != "required" {
		t.Fatalf("edit with an empty name: %v", err)
	}
}
