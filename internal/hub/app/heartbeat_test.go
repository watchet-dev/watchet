package app_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// heartbeatSink records the fake-clock time of every heartbeat request.
func heartbeatSink(t *testing.T, now func() time.Time) (string, <-chan time.Time) {
	t.Helper()
	hits := make(chan time.Time, 8)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits <- now()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(sink.Close)
	return sink.URL + "/hb-canary", hits
}

func heartbeatHub(t *testing.T, env map[string]string) (*apptest.Hub, <-chan time.Time) {
	t.Helper()
	var h *apptest.Hub
	address, hits := heartbeatSink(t, func() time.Time { return h.Clock().Now() })
	env["WATCHET_DEV"] = "true"
	env["WATCHET_HEARTBEAT_URL"] = address
	h = apptest.New(t, apptest.WithEnv(env), apptest.WithAdmin())
	return h, hits
}

// noHit fails when a heartbeat arrives within a short real-time window.
func noHit(t *testing.T, hits <-chan time.Time, when string) {
	t.Helper()
	select {
	case <-hits:
		t.Fatalf("heartbeat sent %s", when)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestS0_A13_HeartbeatEveryMinuteWhileHealthy(t *testing.T) {
	h, hits := heartbeatHub(t, map[string]string{})
	start := h.Clock().Now()
	for _, want := range []time.Duration{time.Minute, 2 * time.Minute} {
		h.Clock().Advance(want - time.Second - h.Clock().Now().Sub(start))
		noHit(t, hits, "before the minute")
		h.Clock().Advance(time.Second)
		select {
		case hit := <-hits:
			if got := hit.Sub(start); got != want {
				t.Fatalf("heartbeat at %s, want %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no heartbeat at %s", want)
		}
	}
}

func TestS0_A13_NoHeartbeatWhileDiskUnhealthy(t *testing.T) {
	h, hits := heartbeatHub(t, map[string]string{"WATCHET_MIN_FREE_MB": "1048576", "WATCHET_BACKUP_MIN_FREE_GB": "2048"})
	for range 3 {
		if err := h.RunJob("health_probe"); err != nil {
			t.Fatal(err)
		}
	}
	var health struct{ Components map[string]struct{ OK bool } }
	response := h.Login(apptest.AdminEmail, apptest.Password).Do("GET", "/api/watchet/health", nil)
	response.Decode(&health)
	if disk, ok := health.Components["disk"]; response.Status() != http.StatusServiceUnavailable || !ok || disk.OK {
		t.Fatalf("health %d, disk component %+v", response.Status(), health.Components["disk"])
	}
	if err := h.RunJob("heartbeat"); err != nil {
		t.Fatal(err)
	}
	h.Clock().Advance(time.Minute)
	noHit(t, hits, "while the disk is unhealthy")
}
