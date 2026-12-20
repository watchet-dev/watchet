package domain

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func fixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", path))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestS12_LKP_1_Candidates(t *testing.T) {
	t.Parallel()
	for host, want := range map[string][]string{
		"www.shop.example.co.uk":  {"www.shop.example.co.uk", "shop.example.co.uk", "example.co.uk", "co.uk"},
		"Example.COM.":            {"example.com"},
		"xn--80ak6aa92e.xn--p1ai": {"xn--80ak6aa92e.xn--p1ai"},
		"192.0.2.1":               nil,
		"2001:db8::1":             nil,
		"localhost":               nil,
		"printer":                 nil,
		"nas.local":               nil,
		"app.internal":            nil,
		"site.test":               nil,
		"www.example":             nil,
		"router.home.arpa":        nil,
		"files.lan":               nil,
		"":                        nil,
		"bad..name.com":           nil,
	} {
		if got := Candidates(host); !slices.Equal(got, want) {
			t.Errorf("Candidates(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestS12_LKP_2_ParseRDAP(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		state      State
		expires    string
		err        string
	}{
		{name: "example.com", body: string(fixture(t, "rdap/example.com.json")), state: Registered, expires: "2027-08-13T04:00:00Z"},
		{name: "example.org", body: string(fixture(t, "rdap/example.org.json")), state: Registered, expires: "2027-08-30T04:00:00Z"},
		{name: "example.nl", body: `{"objectClassName":"domain","ldhName":"example.nl","events":[{"eventAction":"registration","eventDate":"1999-01-01T00:00:00Z"}]}`, state: Registered},
		{name: "www.example.com", body: `{"objectClassName":"domain","ldhName":"example.com","events":[{"eventAction":"expiration","eventDate":"2027-08-13T04:00:00Z"}]}`, state: Absent},
		{name: "example.com", body: `{"objectClassName":"entity"}`, state: Failed, err: ErrBadResponse},
		{name: "example.com", body: `{"objectClassName":"domain","events":[{"eventAction":"expiration","eventDate":"soon"}]}`, state: Failed, err: ErrBadResponse},
		{name: "example.com", body: `<html>`, state: Failed, err: ErrBadResponse},
	} {
		got := parseRDAP([]byte(tc.body), tc.name)
		if got.State != tc.state || got.Error != tc.err || got.Source != "rdap" || formatDate(got.Expires) != tc.expires {
			t.Errorf("%s %.40s: %+v", tc.name, tc.body, got)
		}
	}
}

func TestS12_LKP_2_ParseBootstrap(t *testing.T) {
	t.Parallel()
	zones, err := parseBootstrap(fixture(t, "iana/dns.json"))
	if err != nil {
		t.Fatal(err)
	}
	for tld, want := range map[string]string{
		"com": "https://rdap.verisign.com/com/v1/",
		"org": "https://rdap.publicinterestregistry.org/rdap/",
		"ru":  "",
		"io":  "",
		"kg":  "", // the bootstrap names only http://rdap.cctld.kg/
	} {
		if zones[tld] != want {
			t.Errorf("%s = %q, want %q", tld, zones[tld], want)
		}
	}
	if len(zones) < 1000 {
		t.Errorf("only %d zones with HTTPS RDAP", len(zones))
	}
	if _, err := parseBootstrap([]byte(`{"services":"no"}`)); err == nil {
		t.Error("a malformed bootstrap was accepted")
	}
}

func TestS12_LKP_3_ParseWHOIS(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		file, name string
		state      State
		expires    string
		err        string
	}{
		{file: "whois/example.ru.txt", name: "example.ru", state: Registered, expires: "2027-07-06T21:00:00Z"},
		{file: "whois/example.md.txt", name: "example.md", state: Registered, expires: "2030-09-05T00:00:00Z"},
		{file: "whois/example.io.txt", name: "example.io", state: Registered, expires: "2027-05-01T00:00:02Z"},
		{file: "whois/example.eu.txt", name: "example.eu", state: Registered},
		{file: "whois/example.de.txt", name: "example.de", state: Registered},
		{file: "whois/www.example.de.txt", name: "www.example.de", state: Absent},
		{file: "whois/absent.md.txt", name: "no-such-domain-watchet-test.md", state: Absent},
		{file: "whois/absent.io.txt", name: "no-such-domain-watchet-test.io", state: Absent},
		{file: "whois/absent.eu.txt", name: "no-such-domain-watchet-test.eu", state: Absent},
		{file: "whois/absent.de.txt", name: "no-such-domain-watchet-test.de", state: Absent},
	} {
		got := parseWHOIS(fixture(t, tc.file), tc.name)
		if got.State != tc.state || got.Error != tc.err || got.Source != "whois" || formatDate(got.Expires) != tc.expires {
			t.Errorf("%s: %+v", tc.file, got)
		}
	}
	for text, want := range map[string]Result{
		"":                                       {State: Failed, Error: ErrRateLimited, Source: "whois"},
		"% Query rate limit exceeded. Try later": {State: Failed, Error: ErrRateLimited, Source: "whois"},
		"Welcome to the registry\n":              {State: Failed, Error: ErrBadResponse, Source: "whois"},
		"domain: example.ru\nNo entries found for the selected source(s).\n": {State: Absent, Source: "whois"},
		"Domain Name: EXAMPLE.RU\nExpiration Date: 2027-02-03\n":             {State: Registered, Source: "whois", Expires: time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)},
		"domain_name: example.ru\nexpires: 03.02.2027\n":                     {State: Registered, Source: "whois", Expires: time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)},
	} {
		name := "example.ru"
		if got := parseWHOIS([]byte(text), name); got != want && (want.State != Registered || got.State != Registered || !got.Expires.Equal(want.Expires)) {
			t.Errorf("%q: %+v, want %+v", text, got, want)
		}
	}
}

func TestS12_LKP_3_ParseReferral(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]zone{
		"iana/ru.txt":  {whois: "whois.tcinet.ru", public: true},
		"iana/gr.txt":  {public: true},
		"iana/lan.txt": {},
	} {
		if got, failure := parseReferral(fixture(t, file)); got.whois != want.whois || got.public != want.public || failure.State != "" {
			t.Errorf("%s: %+v %+v, want %+v", file, got, failure, want)
		}
	}
	if got, _ := parseReferral([]byte("domain: XX\nwhois: evil host; rm\n")); got.whois != "" || !got.public {
		t.Errorf("an invalid WHOIS host was accepted: %+v", got)
	}
	for body, code := range map[string]string{"": ErrRateLimited, " \r\n": ErrRateLimited, "% IANA WHOIS server\n<html>": ErrBadResponse} {
		if got, failure := parseReferral([]byte(body)); got.public || failure.State != Failed || failure.Error != code {
			t.Errorf("%q: %+v %+v, want a %s failure", body, got, failure, code)
		}
	}
}

func TestS12_LKP_3_Dates(t *testing.T) {
	t.Parallel()
	want := time.Date(2027, 7, 6, 0, 0, 0, 0, time.UTC)
	for _, text := range []string{
		"2027-07-06", "2027-07-06T00:00:00Z", "2027-07-06T03:00:00+03:00", "2027-07-06 00:00:00",
		"2027-07-06T00:00:00.000Z", "2027.07.06", "2027/07/06", "06.07.2027", "06-Jul-2027", "06 Jul 2027",
		"2027-07-06 (YYYY-MM-DD)", "2027-07-06T00:00:00Z UTC",
	} {
		if got, ok := parseDate(text); !ok || !got.Equal(want) {
			t.Errorf("parseDate(%q) = %v, %v", text, got, ok)
		}
	}
	for _, text := range []string{"", "never", "2027-13-40", "99"} {
		if _, ok := parseDate(text); ok {
			t.Errorf("parseDate(%q) accepted", text)
		}
	}
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func TestS12_LKP_3_S12_LKP_6_UnreadableExpiryIsAFailure(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]Result{
		"Domain Name: example.ru\nRegistry Expiry Date: soon\n":       {State: Failed, Error: ErrBadResponse, Source: "whois"},
		"Domain Name: example.ru\nExpiration Date: not disclosed\n":   {State: Failed, Error: ErrBadResponse, Source: "whois"},
		"Domain Name: other.ru\nRegistry Expiry Date: soon\n":         {State: Absent, Source: "whois"},
		"Domain Name: example.ru\nRegistrar: Example Registrar Ltd\n": {State: Registered, Source: "whois"},
	} {
		if got := parseWHOIS([]byte(text), "example.ru"); got != want {
			t.Errorf("%q: %+v, want %+v", text, got, want)
		}
	}
}
