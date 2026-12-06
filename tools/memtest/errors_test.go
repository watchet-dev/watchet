//go:build memtest

package memtest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/test/errtracktest"
	"github.com/watchet-dev/watchet/test/hubtest"
)

type ingestSample struct {
	started time.Time
	result  errtracktest.Result
	err     error
}

func TestS4_1_ErrorsProfile(t *testing.T) {
	if *metricsProfile != "errors" {
		t.Skip("owner Pi profile, use -profile errors")
	}
	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	t.Cleanup(bot.Close)
	_, roots := combinedCertificates(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), 1)
	h := combinedHub(t, roots, bot.URL)
	h.StartReady(45 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	group := setupCombinedWorkspace(t, h, admin, 1)
	clients := profileErrorProjects(t, h, admin, []combinedWorkspace{group}, 5, 60)
	fixtures := profileErrorFixtures(t)
	initial, _ := stage3DataSize(t, h.Dir)
	var peak float64
	measure := func(phase string, d, every time.Duration) []ingestSample {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), d)
		defer cancel()
		active := startErrorLoad(ctx, clients, fixtures, every)
		started := clock.Real().Now()
		nextReport := started.Add(time.Minute)
		for ctx.Err() == nil {
			r := h.Do(h.Client(), http.MethodGet, hubtest.API+"/self/metrics", nil,
				"Authorization", "Bearer "+combinedToken).Want(t, 200, "")
			peak = max(peak, readSiteMetric(t, string(r.Body), "watchet_process_resident_memory_bytes"))
			if now := clock.Real().Now(); !now.Before(nextReport) {
				t.Logf("%s ingest progress %s/%s, peak RSS %.0f bytes", phase, now.Sub(started).Round(time.Second), d, peak)
				nextReport = nextReport.Add(time.Minute)
			}
			if err := clock.Real().Sleep(ctx, 5*time.Second); err != nil {
				break
			}
		}
		return collectErrorLoad(active)
	}
	steady := measure("steady", 30*time.Minute, 18*time.Second)
	reportIngest(t, "steady", steady, true, true)
	var page struct{ Items []struct{ ID string } }
	h.Do(admin, http.MethodGet, group.base+"/errors/projects", nil).Want(t, 200, "").Decode(t, &page)
	for _, p := range page.Items {
		h.Do(admin, http.MethodPatch, group.base+"/errors/projects/"+p.ID,
			map[string]int{"rate_limit_per_min": 600}).Want(t, 200, "")
	}
	burst := measure("burst", time.Minute, 100*time.Millisecond)
	reportIngest(t, "burst", burst, false, false)
	final, _ := stage3DataSize(t, h.Dir)
	t.Logf("errors peak RSS %.0f bytes, data growth %d bytes", peak, final-initial)
	h.Stop()
}

func profileErrorProjects(t *testing.T, h *hubtest.Hub, admin *http.Client, groups []combinedWorkspace, count, limit int) []errtracktest.Client {
	t.Helper()
	out := make([]errtracktest.Client, 0, count)
	for i := range count {
		var p struct {
			IntID int64  `json:"int_id"`
			Key   string `json:"public_key"`
		}
		h.Do(admin, http.MethodPost, groups[i%len(groups)].base+"/errors/projects", map[string]any{
			"name": fmt.Sprintf("Errors %d", i+1), "rate_limit_per_min": limit,
		}).Want(t, 201, "").Decode(t, &p)
		out = append(out, errtracktest.Client{HTTP: h.Client(), Hub: h.Origin, Project: p.IntID, Key: p.Key})
	}
	return out
}

func profileErrorFixtures(t *testing.T) []errtracktest.Fixture {
	t.Helper()
	dir := "../../internal/hub/errtrack/testdata/sentry"
	names := []string{
		"laravel-boom", "laravel-chained", "laravel-message", "laravel-private",
		"browser-typeerror", "browser-rejection", "browser-message", "store-legacy",
	}
	out := make([]errtracktest.Fixture, len(names))
	for i, name := range names {
		f, err := errtracktest.Load(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = f
	}
	return out
}

func startErrorLoad(ctx context.Context, clients []errtracktest.Client, fixtures []errtracktest.Fixture, every time.Duration) <-chan []ingestSample {
	done := make(chan []ingestSample, len(clients))
	c := clock.Real()
	start := c.Now()
	for i, client := range clients {
		go func() {
			var samples []ingestSample
			defer func() { done <- samples }()
			at := start.Add(time.Duration(i) * every / time.Duration(len(clients)))
			for n := i; c.Sleep(ctx, at.Sub(c.Now())) == nil; n++ {
				f := fixtures[n%len(fixtures)]
				sample := ingestSample{started: c.Now()}
				body, err := f.WithID(errtracktest.ID())
				if err != nil {
					sample.err = err
					samples = append(samples, sample)
					return
				}
				sample.result, sample.err = client.Send(ctx, f.Endpoint, body,
					errtracktest.Options{Encoding: f.Encoding, ContentType: f.ContentType})
				if ctx.Err() != nil {
					return
				}
				samples = append(samples, sample)
				at = at.Add(every)
			}
		}()
	}
	return done
}

func collectErrorLoad(done <-chan []ingestSample) []ingestSample {
	var out []ingestSample
	for range cap(done) {
		out = append(out, (<-done)...)
	}
	return out
}

func reportIngest(t *testing.T, phase string, samples []ingestSample, require200, gateLatency bool) {
	t.Helper()
	latencies := make([]time.Duration, 0, len(samples))
	statuses := map[int]int{}
	var failures int
	var firstError error
	for _, s := range samples {
		if s.err != nil {
			firstError = s.err
			failures++
			continue
		}
		statuses[s.result.Status]++
		latencies = append(latencies, s.result.Latency)
	}
	if len(latencies) == 0 {
		t.Fatalf("%s measured no ingest responses (%v)", phase, firstError)
	}
	slices.Sort(latencies)
	p95 := latencies[(95*len(latencies)+99)/100-1]
	t.Logf("%s ingest samples %v, p95 %s, request failures %d", phase, statuses, p95, failures)
	for status := range statuses {
		if status != 200 && (require200 || status != 429) {
			t.Errorf("%s ingest received HTTP %d", phase, status)
		}
	}
	if failures != 0 {
		t.Errorf("%s ingest had %d request failures (%v)", phase, failures, firstError)
	}
	if gateLatency && p95 > 50*time.Millisecond {
		t.Errorf("%s ingest p95 %s exceeds 50ms", phase, p95)
	}
}
