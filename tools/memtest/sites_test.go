//go:build memtest

package memtest

import (
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/test/hubtest"
)

const sitesToken = "memtest-sites-metrics-fixture-token"

func TestS2_1_S2_2_SitesProfile(t *testing.T) {
	if os.Getenv("WATCHET_MEMTEST_PROFILE") != "sites" {
		t.Skip("owner Pi profile, run make memtest-sites")
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	target := httptest.NewServer(handler)
	t.Cleanup(target.Close)
	h := hubtest.New(t, "watchet-sitestest")
	ports, roots := sitesCertificates(t, handler)
	h.Env = append(h.Env, "WATCHET_TEST_EGRESS_LOOPBACK=1", "WATCHET_TEST_HOSTS=example.com=127.0.0.1",
		"WATCHET_TEST_SITE_METRICS=1", "WATCHET_METRICS_TOKEN="+sitesToken, "WATCHET_TEST_ROOTS="+roots)
	h.StartReady(5 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	h.Do(admin, "PATCH", hubtest.API+"/settings",
		map[string]string{"netcheck_targets": strings.TrimPrefix(target.URL, "http://")}).Want(t, 200, "")
	var ws struct{ ID, Slug string }
	h.Do(admin, "POST", hubtest.API+"/workspaces", map[string]string{"name": "Sites profile", "slug": "sites"}).
		Want(t, 201, "").Decode(t, &ws)
	base := hubtest.API + "/w/" + ws.Slug
	h.Do(admin, "POST", base+"/members/self", map[string]string{"role": "developer"},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "member.self", ws.ID)).Want(t, 200, "")
	h.Do(admin, "PATCH", hubtest.API+"/workspaces/"+ws.ID+"/limits", map[string]bool{"allow_private_targets": true},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "workspace.limits", ws.ID)).Want(t, 200, "")

	baseURL := strings.Replace(target.URL, "127.0.0.1", "example.com", 1)
	for i, port := range ports {
		h.Do(admin, "POST", base+"/sites", map[string]any{
			"name": fmt.Sprintf("Monitor %02d", i+1),
			"url":  baseURL, "interval_s": 60,
		}).Want(t, 201, "")
		h.Do(admin, "POST", base+"/ssl", map[string]any{"host": "example.com", "port": port}).Want(t, 201, "")
	}
	h.Do(admin, "GET", "/", nil).Want(t, 200, "")
	var worst, spacing float64
	for minute := range 60 {
		if err := clock.Real().Sleep(t.Context(), time.Minute); err != nil {
			t.Fatal(err)
		}
		raw := h.Do(h.Client(), "GET", hubtest.API+"/self/metrics", nil, "Authorization", "Bearer "+sitesToken).Want(t, 200, "").Body
		// The 10-minute drift window holds the creation burst of all monitors until minute 10.
		if minute >= 10 {
			worst = max(worst, readSiteMetric(t, string(raw), `watchet_check_drift_seconds{quantile="0.99"}`))
		}
		spacing = readSiteMetric(t, string(raw), "watchet_test_check_start_spacing_seconds_min")
		if minute%10 == 9 {
			t.Logf("sampled %d minutes", minute+1)
		}
	}
	rss := readRSS(t, h.PID())
	t.Logf("%s Sites RSS %d bytes, max sampled drift p99 after warm-up %.6fs, minimum start spacing %.6fs", runtime.GOARCH, rss, worst, spacing)
	if rss > 60*mb || worst > 1 || spacing < 0.025 {
		t.Fatal("Sites profile exceeded its RSS, drift or spacing bound")
	}
	var targets struct {
		Items []struct{ State string }
	}
	h.Do(admin, "GET", base+"/ssl", nil).Want(t, 200, "").Decode(t, &targets)
	if len(targets.Items) != 20 {
		t.Fatal("SSL profile is incomplete")
	}
	for _, target := range targets.Items {
		if target.State != "ok" {
			t.Fatalf("SSL observation did not succeed: %s", target.State)
		}
	}
	h.Stop()
}

func sitesCertificates(t *testing.T, handler http.Handler) ([]int, string) {
	t.Helper()
	var certs []byte
	ports := make([]int, 0, 20)
	for range 20 {
		target := httptest.NewTLSServer(handler)
		t.Cleanup(target.Close)
		_, port, err := net.SplitHostPort(target.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		number, err := strconv.Atoi(port)
		if err != nil {
			t.Fatal(err)
		}
		ports = append(ports, number)
		certs = append(certs, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: target.Certificate().Raw})...)
	}
	roots := filepath.Join(t.TempDir(), "site-roots.pem")
	if err := os.WriteFile(roots, certs, 0o600); err != nil {
		t.Fatal(err)
	}
	return ports, roots
}

func readSiteMetric(t *testing.T, body, name string) float64 {
	t.Helper()
	for line := range strings.SplitSeq(body, "\n") {
		if value, ok := strings.CutPrefix(line, name+" "); ok {
			n, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
	}
	t.Fatalf("missing metric %s", name)
	return 0
}
