package sites

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func testFields(t *testing.T, text string) Fields {
	t.Helper()
	var fields Fields
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func TestS2_VAL_1_S2_VAL_2_S2_VAL_5_SiteDefaults(t *testing.T) {
	t.Parallel()
	s := egress.New(nil, nil)
	now := time.Unix(1, 0)
	for _, tc := range []struct {
		input, canon, name, code string
		ssl, private             bool
	}{
		{`{"url":"HTTPS://EXAMPLE.test.:443/path?secret=fixture#drop"}`, "https://example.test/path?secret=fixture", "example.test", "", true, false},
		{`{"url":"http://example.test:80/test", "name":"  Health  "}`, "http://example.test/test", "Health", "", false, false},
		{`{"url":"https://example.test","tls_skip_verify":true}`, "https://example.test", "example.test", "", false, false},
		{`{"url":"http://192.168.1.10/"}`, "", "", "not_allowed", false, false},
		{`{"url":"http://192.168.1.10/"}`, "http://192.168.1.10/", "192.168.1.10", "", false, true},
		{`{"url":"http://[64:ff9b::a00:5]/"}`, "", "", "not_allowed", false, false},
		{`{"url":"https://user:fixture@example.test"}`, "", "", "invalid", false, false},
		{`{"url":"http://example.test:65536"}`, "", "", "invalid", false, false},
		{`{"url":"http://á.example.test"}`, "", "", "invalid", false, false},
	} {
		got, _, _, err := validateSite(testFields(t, tc.input), Site{}, "", nil, true, siteRules{now: now, allow: s.Allows, policy: egress.Policy{AllowPrivate: tc.private}})
		if tc.code != "" {
			var invalid *httpx.Error
			if !errors.As(err, &invalid) || invalid.Fields["url"].Code != tc.code {
				t.Errorf("wanted %s for %s: %v", tc.code, tc.input, err)
			}
			continue
		}
		if err != nil || got.URL != tc.canon || got.Name != tc.name || got.CheckSSL != tc.ssl || got.IntervalS != 60 || got.TimeoutMS != 10000 {
			t.Errorf("config: %+v, %v", got, err)
		}
	}
	allow := s.Allows
	for _, input := range []string{
		`{"url":"http://example.test","check_ssl":true}`,
		`{"url":"https://example.test","tls_skip_verify":true,"check_ssl":true}`,
	} {
		_, _, _, err := validateSite(testFields(t, input), Site{}, "", nil, true, siteRules{now: now, allow: allow, policy: egress.Policy{}})
		var invalid *httpx.Error
		if !errors.As(err, &invalid) || invalid.Fields["check_ssl"].Code != "invalid" {
			t.Errorf("wrong certificate configuration error: %v", err)
		}
	}
}

func TestS2_VAL_3_S2_VAL_6_AggregateInvalidFields(t *testing.T) {
	t.Parallel()
	raw := testFields(t, `{"url":"https://example.test","interval_s":29,"timeout_ms":60002,
 "fail_threshold":0,"latency_threshold_ms":40,"expected_status":"99","keyword":"abc","method":"HEAD",
 "body":"no","tags":["foo"," foo "],"muted_until_ms":99}`)
	_, _, _, err := validateSite(raw, Site{}, "", nil, true, siteRules{now: time.Unix(1, 0), allow: egress.New(nil, nil).Allows, policy: egress.Policy{}})
	var invalid *httpx.Error
	if !errors.As(err, &invalid) {
		t.Fatalf("wanted validation error: %v", err)
	}
	for _, name := range strings.Fields("interval_s timeout_ms fail_threshold latency_threshold_ms expected_status keyword body tags muted_until_ms") {
		if _, ok := invalid.Fields[name]; !ok {
			t.Errorf("missing field error for %s: %+v", name, invalid.Fields)
		}
	}
}

func TestS2_VAL_4_S2_API_3_MergeHeaders(t *testing.T) {
	t.Parallel()
	old := map[string]string{"X-Keep": "keep-value", "X-Remove": "removed-value"}
	for _, tc := range []struct {
		text string
		good bool
	}{
		{`{"headers":{"x-keep":"••••", "X-New":"added"}}`, true},
		{`{"headers":{"X-Unknown":"••••"}}`, false},
		{`{"headers":{"Host":"invalid"}}`, false},
		{`{"headers":{"Proxy-Test":"invalid"}}`, false},
		{`{"headers":{"X-Keep":"••••","x-keep":"duplicate"}}`, false},
		{`{"headers":{"X-Keep":"first","X-Keep":"second"}}`, false},
		{`{"headers":{"X-Test":"line\r\nvalue"}}`, false},
	} {
		settings := validSiteDefaults()
		settings.URL = "https://example.test"
		settings.Name = "Fixture"
		_, got, _, err := validateSite(testFields(t, tc.text), settings, settings.URL, old, false, siteRules{now: time.Unix(1, 0), allow: egress.New(nil, nil).Allows, policy: egress.Policy{}})
		if tc.good {
			if err != nil || len(got) != 2 || got["X-Keep"] != "keep-value" || got["X-New"] != "added" {
				t.Errorf("headers did not merge: %v", err)
			}
		} else {
			var invalid *httpx.Error
			if !errors.As(err, &invalid) || invalid.Fields["headers"].Code != "invalid" {
				t.Errorf("invalid header accepted: %s, %v", tc.text, err)
			}
		}
	}
}

func TestS2_API_3_StoredHeadersStayOnOrigin(t *testing.T) {
	t.Parallel()
	old := map[string]string{"X-Keep": "keep-value"}
	for _, tc := range []struct {
		text string
		good bool
	}{
		{`{"url":"https://example.test:443/other"}`, true},
		{`{"url":"https://elsewhere.test/"}`, false},
		{`{"url":"http://example.test/"}`, false},
		{`{"url":"https://example.test:8443/"}`, false},
		{`{"url":"https://elsewhere.test/","headers":{"X-Keep":"••••"}}`, false},
		{`{"url":"https://elsewhere.test/","headers":{"X-Keep":"fresh"}}`, true},
		{`{"url":"https://elsewhere.test/","headers":{}}`, true},
	} {
		settings := validSiteDefaults()
		settings.URL = "https://example.test/"
		settings.Name = "Fixture"
		_, _, _, err := validateSite(testFields(t, tc.text), settings, settings.URL, old, false, siteRules{now: time.Unix(1, 0), allow: egress.New(nil, nil).Allows, policy: egress.Policy{}})
		var invalid *httpx.Error
		rejected := errors.As(err, &invalid) && invalid.Fields["headers"].Code == "invalid"
		if tc.good && err != nil || !tc.good && !rejected {
			t.Errorf("%s: good=%v, err=%v", tc.text, tc.good, err)
		}
	}
}

func TestS2_VAL_7_SSLCanonicalHost(t *testing.T) {
	t.Parallel()
	allow := egress.New(nil, nil).Allows
	ssl, _, err := validateTarget(testFields(t, `{"host":"EXAMPLE.test.","port":4443}`), SSLTarget{}, true, time.Unix(1, 0), 3, allow, egress.Policy{})
	if err != nil || ssl.Host != "example.test" || ssl.Port != 4443 || !ssl.Enabled {
		t.Fatalf("SSL config: %+v, %v", ssl, err)
	}
	_, _, err = validateTarget(testFields(t, `{"host":"169.254.169.254","port":0}`), SSLTarget{}, true, time.Unix(1, 0), 3, allow, egress.Policy{AllowPrivate: true})
	var invalid *httpx.Error
	if !errors.As(err, &invalid) || invalid.Fields["host"].Code != "not_allowed" || invalid.Fields["port"].Code != "out_of_range" {
		t.Fatalf("SSL validation: %v", err)
	}
}
