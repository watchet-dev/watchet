package errtracktest

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestFixtureReplayPreservesLength(t *testing.T) {
	const dir = "../../internal/hub/errtrack/testdata/sentry"
	for _, name := range []string{
		"laravel-boom", "laravel-chained", "laravel-private", "laravel-message",
		"browser-typeerror", "browser-rejection", "browser-message", "store-legacy",
	} {
		t.Run(name, func(t *testing.T) {
			f, err := Load(dir, name)
			if err != nil {
				t.Fatal(err)
			}
			id := ID()
			raw, err := f.WithID(id)
			if err != nil {
				t.Fatal(err)
			}
			if f.Endpoint != "store" {
				_, item, _ := bytes.Cut(raw, []byte("\n"))
				header, payload, _ := bytes.Cut(item, []byte("\n"))
				var itemHeader struct{ Length int }
				if err := json.Unmarshal(header, &itemHeader); err != nil || itemHeader.Length != len(payload) {
					t.Fatalf("fixture frame length %d, want %d (%v)", itemHeader.Length, len(payload), err)
				}
				raw = payload
			}
			var event struct {
				ID string `json:"event_id"`
			}
			if err := json.Unmarshal(raw, &event); err != nil || event.ID != id {
				t.Fatalf("replay ID %q, want %q (%v)", event.ID, id, err)
			}
		})
	}
}

func TestClientSendsEncodedEnvelope(t *testing.T) {
	event := Event{ID: ID(), Message: "fixture message"}
	body := event.Envelope()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/1/envelope/" || r.URL.Query().Get("sentry_key") != "fixture-key" ||
			r.Header.Get("Content-Encoding") != "gzip" || r.Header.Get("Origin") != "https://fixture.test" ||
			r.Header.Get("Content-Type") != "text/plain" {
			http.Error(w, "request properties differ", 400)
			return
		}
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			http.Error(w, "invalid gzip", 400)
			return
		}
		defer z.Close()
		data, err := io.ReadAll(io.LimitReader(z, 64<<10))
		if err != nil || !bytes.Equal(data, body) {
			http.Error(w, "body differs", 400)
			return
		}
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(429)
		_, _ = io.WriteString(w, strconv.Quote(event.ID))
	}))
	t.Cleanup(server.Close)
	c := Client{HTTP: server.Client(), Hub: server.URL, Project: 1, Key: "fixture-key"}
	r, err := c.Send(t.Context(), "envelope", body, Options{
		KeySource: "query", Encoding: "gzip",
		Origin: "https://fixture.test", ContentType: "text/plain",
	})
	if err != nil || r.Status != 429 || r.RetryAfter != "5" || r.Latency <= 0 || !strings.Contains(string(r.Body), event.ID) {
		t.Fatalf("client response %+v (%v)", r, err)
	}
}
