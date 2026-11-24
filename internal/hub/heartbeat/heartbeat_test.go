package heartbeat_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/heartbeat"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

func TestS0_HB_1_S0_HB_2(t *testing.T) {
	fake := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	var log bytes.Buffer
	healthy := false
	hits := 0
	service := heartbeat.New("https://heartbeat.example/fixture-private-path", fake, slog.New(slog.NewTextHandler(&log, nil)), func() bool { return healthy },
		transport(func(r *http.Request) (*http.Response, error) {
			hits++
			if r.Method != "GET" || !strings.HasPrefix(r.Header.Get("User-Agent"), "watchet/") || r.Header.Get("Cookie") != "" {
				t.Fatal("unexpected heartbeat request")
			}
			return &http.Response{StatusCode: 500, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
		}))
	run := func() {
		t.Helper()
		if err := service.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if hits != 0 {
		t.Fatal("heartbeat ran while unhealthy")
	}
	healthy = true
	run()
	fake.Advance(time.Minute)
	run()
	if hits != 2 || strings.Count(log.String(), "level=WARN") != 1 {
		t.Fatal("wrong heartbeat failure cadence")
	}
	fake.Advance(9 * time.Minute)
	run()
	if strings.Count(log.String(), "level=WARN") != 2 || strings.Contains(log.String(), "fixture-private-path") {
		t.Fatal("wrong heartbeat warning cadence or leaked URL path")
	}
}

func TestS0_HB_1_redirectCap(t *testing.T) {
	fake := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	hits := 0
	service := heartbeat.New("https://heartbeat.example/start", fake, slog.New(slog.DiscardHandler), func() bool { return true },
		transport(func(_ *http.Request) (*http.Response, error) {
			hits++
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"/again"}, "Set-Cookie": {"secret=fixture; Path=/"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		}))
	if err := service.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if hits != 4 {
		t.Fatalf("requests = %d, want 4", hits)
	}
}
