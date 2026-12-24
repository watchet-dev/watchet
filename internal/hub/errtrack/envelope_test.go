package errtrack

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testEventID = "0123456789abcdef0123456789abcdef"

func item(kind, payload string, sized bool) string {
	if sized {
		return fmt.Sprintf("{\"type\":%q,\"length\":%d}\n%s\n", kind, len(payload), payload)
	}
	return fmt.Sprintf("{\"type\":%q}\n%s\n", kind, payload)
}

func TestS4_ENV_1_S4_ENV_2_S4_ENV_3_S4_ENV_4_S4_ENV_5_EnvelopeItems(t *testing.T) {
	t.Parallel()
	ok := item("event", `{"event_id":"`+testEventID+`"}`, true)
	big := strings.Repeat("a", 1<<20+1)
	for _, tc := range []struct {
		name, body                     string
		events, invalid, size, skipped int64
		bad                            bool
	}{
		{name: "missing", bad: true},
		{name: "not JSON", body: "bad", bad: true},
		{name: "non-object", body: "[]\n", bad: true},
		{name: "large header", body: `{"ignored":"` + strings.Repeat("a", 64<<10) + `"}`, bad: true},
		{name: "large item header stops", body: "{}\n" + ok + `{"type":"x","length":0,"a":"` + strings.Repeat("a", 8<<10) + "\"}\n\n" + ok, events: 1, invalid: 1},
		{name: "item header after a large envelope header", body: `{"a":"` + strings.Repeat("a", 60<<10) + "\"}\n" + ok, events: 1},
		{name: "mixed framing", body: "{}\n\n" + ok + item("event", "{}", false) + "\n", events: 2},
		{name: "EOF separator", body: "{}\n" + strings.TrimSuffix(ok, "\n"), events: 1},
		{name: "invalid separator stops", body: "{}\n" + ok + `{"type":"event","length":2}` + "\n{}!" + ok, events: 1, invalid: 1},
		{name: "truncated payload", body: "{}\n" + ok + `{"type":"event","length":10}` + "\n{}", events: 1, bad: true},
		{name: "invalid item header stops", body: "{}\n" + ok + "42\n" + ok, events: 1, invalid: 1},
		{name: "null length stops", body: "{}\n" + ok + `{"type":"event","length":null}` + "\n" + ok, events: 1, invalid: 1},
		{name: "invalid payload among good", body: "{}\n" + ok + item("event", "[]", false) + ok, events: 2, invalid: 1},
		{name: "large declared payload", body: "{}\n" + item("event", big, true) + ok, events: 1, size: 1},
		{name: "large line payload", body: "{}\n" + item("event", big, false) + ok, events: 1, size: 1},
		{name: "event 11", body: "{}\n" + strings.Repeat(ok, 11), events: 10, invalid: 1},
		{name: "item 101", body: "{}\n" + strings.Repeat(item("attachment", "", false), 100) + ok, skipped: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got int64
			result, err := parseEnvelope(strings.NewReader(tc.body), func() bool { return true }, func(b []byte, _ string) string {
				got++
				return payloadID(b)
			})
			if (err != nil) != tc.bad || got != tc.events || result.drops.invalid != tc.invalid || result.drops.size != tc.size || result.skipped != tc.skipped {
				t.Fatalf("result %+v, processed=%d, err=%v", result, got, err)
			}
		})
	}
	for _, kind := range strings.Fields("session sessions client_report transaction span profile profile_chunk replay_event replay_recording check_in statsd metric_buckets attachment user_report feedback another") {
		res, err := parseEnvelope(strings.NewReader("{}\n"+item(kind, "not JSON", true)), func() bool { return true }, func([]byte, string) string {
			t.Fatalf("%s was passed to event parser", kind)
			return ""
		})
		if err != nil || res.skipped != 1 || res.drops != (dropCounts{}) {
			t.Errorf("%s: %+v %v", kind, res, err)
		}
	}
}

func TestS4_2_OversizeItemsStream(t *testing.T) {
	// TotalAlloc is process-wide, so this test runs before parallel tests.
	for _, sized := range []bool{true, false} {
		payload := strings.Repeat("a", (5<<20-500)/4)
		data := "{}\n" + strings.Repeat(item("event", payload, sized), 4)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		result, err := parseEnvelope(strings.NewReader(data), func() bool { return true }, func([]byte, string) string {
			t.Fatal("oversized payload was parsed")
			return ""
		})
		runtime.ReadMemStats(&after)
		if allocated := after.TotalAlloc - before.TotalAlloc; !raceEnabled && allocated >= 2<<20 || result.drops.size != 4 || err != nil {
			t.Errorf("length=%t: allocated=%d, result=%+v, err=%v", sized, allocated, result, err)
		}
	}
}

func TestS4_ING_9_ExtraEventToken(t *testing.T) {
	t.Parallel()
	admitted := 0
	event := item("event", "{}", false)
	res, err := parseEnvelope(strings.NewReader("{}\n"+event+event), func() bool { return false }, func([]byte, string) string {
		admitted++
		return testEventID
	})
	if err != nil || res.drops.rate != 2 || admitted != 0 {
		t.Fatalf("parse result = %+v, admitted = %d, err = %v", res, admitted, err)
	}
	tokens := 1
	res, err = parseEnvelope(strings.NewReader("{}\n"+item("session", "{}", false)+event+event), func() bool {
		tokens--
		return tokens >= 0
	}, func([]byte, string) string {
		admitted++
		return testEventID
	})
	if err != nil || res.id != testEventID || res.skipped != 1 || res.drops.rate != 1 || admitted != 1 {
		t.Fatalf("one token: parse result = %+v, admitted = %d, err = %v", res, admitted, err)
	}
}

func TestS4_ENV_6_RouteAdapters(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	if got := f.req("POST", "/api/1/store?sentry_key="+testKey, strings.NewReader(`{"event_id":"`+testEventID+`"}`), nil); got.Code != 200 || !strings.Contains(got.Body.String(), testEventID) {
		t.Fatalf("store route = %d, %s", got.Code, got.Body.String())
	}
	if got := f.req("POST", "/api/1/store?sentry_key="+testKey, strings.NewReader("[]"), nil); got.Code != 400 {
		t.Fatalf("invalid store route = %d", got.Code)
	}
	if got := f.req("POST", "/api/1/security?sentry_key="+testKey, unreadBody{t}, nil); got.Code != 200 {
		t.Fatalf("security route = %d", got.Code)
	}
}

type unreadBody struct{ t *testing.T }

func (b unreadBody) Read([]byte) (int, error) {
	b.t.Fatal("security route read its body")
	return 0, io.EOF
}

func TestS4_ENV_7_CompleteTransportValidation(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	prefix := "{}\n" + strings.Repeat(item("session", "{}", false), 100)
	zip := func(value string) []byte {
		t.Helper()
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		if _, err := io.WriteString(w, value); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for _, tc := range []struct {
		enc  string
		data []byte
		want int
	}{
		{"gzip", zip(prefix + strings.Repeat("a", 5<<20)), 413},
		{"gzip", zip(prefix), 400},
		{"", []byte(prefix + strings.Repeat("a", 1<<20)), 413},
	} {
		if tc.want == 400 {
			tc.data = tc.data[:len(tc.data)-4]
		}
		// A wrapper without a length method makes the router treat this body as chunked.
		body := struct{ io.Reader }{bytes.NewReader(tc.data)}
		if got := f.req("POST", validPath, body, map[string]string{"Content-Encoding": tc.enc}); got.Code != tc.want {
			t.Fatalf("transport returned %d, want %d", got.Code, tc.want)
		}
	}
}

func TestSDKFixturesParse(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir("testdata/sentry")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		t.Run(entry.Name(), func(t *testing.T) {
			dir := filepath.Join("testdata/sentry", entry.Name())
			metadata, err := os.ReadFile(filepath.Join(dir, "request.json"))
			if err != nil {
				t.Fatal(err)
			}
			var meta struct {
				Path    string
				Headers map[string]string
			}
			if err := json.Unmarshal(metadata, &meta); err != nil {
				t.Fatal(err)
			}
			body, err := os.Open(filepath.Join(dir, "body.bin"))
			if err != nil {
				t.Fatal(err)
			}
			defer body.Close()
			var r io.Reader = body
			if meta.Headers["Content-Encoding"] == "gzip" {
				gz, err := gzip.NewReader(body)
				if err != nil {
					t.Fatal(err)
				}
				defer gz.Close()
				r = gz
			}
			events := 0
			process := func(b []byte, _ string) string { events++; return payloadID(b) }
			var result parsedEnvelope
			if strings.Contains(meta.Path, "/store") {
				result, err = parseStore(r, process)
			} else {
				result, err = parseEnvelope(r, func() bool { return true }, process)
			}
			if err != nil || events != 1 || result.id == "" {
				t.Fatalf("fixture result %+v with %d events: %v", result, events, err)
			}
		})
	}
}
