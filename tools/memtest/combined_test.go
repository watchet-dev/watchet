//go:build memtest

package memtest

import (
	"context"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/test/hostmetricstest"
	"github.com/watchet-dev/watchet/test/hubtest"
)

const combinedToken = "stage3-combined-fixture-metrics-token"

type combinedWorkspace struct{ base string }

func TestS3_8_S3_MNT_6_S4_7_S5_8_CombinedProfile(t *testing.T) {
	if *metricsProfile != "combined" {
		t.Skip("owner Pi profile, use -profile combined")
	}
	if *combinedPhase != "default" && *combinedPhase != "max" {
		t.Fatal("phase must be default or max")
	}
	maximum := *combinedPhase == "max"
	workspaces, sampleEvery, sendEvery, mounts, containers, siteEvery := 1, 10, 30, 2, 20, 60
	if maximum {
		workspaces, sampleEvery, sendEvery, mounts, containers, siteEvery = 3, 5, 10, 4, 50, 30
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	plain := httptest.NewServer(handler)
	t.Cleanup(plain.Close)
	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	t.Cleanup(bot.Close)
	ports, certs := combinedCertificates(t, handler, workspaces*20)
	h := combinedHub(t, certs, bot.URL)
	h.StartReady(45 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	h.Do(admin, http.MethodPatch, hubtest.API+"/settings", map[string]string{
		"netcheck_targets": strings.TrimPrefix(plain.URL, "http://"),
	}, "X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "settings.netcheck", "global")).Want(t, 200, "")
	var groups []combinedWorkspace
	var backupJobs []profileBackupJob
	var agents []*hostmetricstest.FakeAgent
	for i := range workspaces {
		group := setupCombinedWorkspace(t, h, admin, i+1)
		groups = append(groups, group)
		size := 256
		if maximum {
			size = 1024
		}
		jobs, _ := prepareBackupProfile(t, h, admin, group.base, 1, size)
		backupJobs = append(backupJobs, jobs[0])
		for j := range 10 {
			name := fmt.Sprintf("workspace-%d-agent-%02d", i+1, j+1)
			agents = append(agents, provisionLoadAgent(t, h, admin, group.base+"/servers", name, len(agents)+1, sampleEvery, sendEvery))
		}
	}
	errorProjects, errorEvery := 2, 3600*time.Millisecond
	if maximum {
		errorProjects, errorEvery = 5, time.Second
	}
	ingestClients := profileErrorProjects(t, h, admin, groups, errorProjects, 60)
	ingestFixtures := profileErrorFixtures(t)
	c := clock.Real()
	phaseStart := c.Now().UTC().Truncate(time.Hour).Add(50 * time.Minute)
	if !phaseStart.After(c.Now()) {
		phaseStart = phaseStart.Add(time.Hour)
	}
	measureStart, end := phaseStart.Add(10*time.Minute), phaseStart.Add(time.Hour)
	t.Logf("phase %s starts at %s UTC, measured window ends at %s UTC", *combinedPhase, phaseStart.Format(time.RFC3339), end.Format(time.RFC3339))
	// Monitors exist before the phase: the 10-minute drift window of the first measured sample must not reach
	// back to their creation burst (owner decision for S2-2, 2026-12-05).
	url := strings.Replace(plain.URL, "127.0.0.1", "example.com", 1)
	for i, group := range groups {
		for j := range 20 {
			h.Do(admin, http.MethodPost, group.base+"/sites", map[string]any{
				"name": fmt.Sprintf("Site %02d", j+1), "url": fmt.Sprintf("%s/%d/%d", url, i, j), "interval_s": siteEvery,
			}).Want(t, 201, "")
		}
	}
	if !maximum {
		createProfileSSL(t, h, admin, groups, ports)
	}
	sleepUntil(t, phaseStart)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	plans := make([]hostmetricstest.Load, len(agents))
	for i := range plans {
		plans[i] = hostmetricstest.Load{
			SampleEvery: time.Duration(sampleEvery) * time.Second, SendEvery: time.Duration(sendEvery) * time.Second,
			Mounts: mounts, Containers: containers,
		}
	}
	if maximum {
		for i, minute := range []int{15, 25, 35, 45} {
			plan := &plans[i]
			plan.PauseFrom = phaseStart.Add(time.Duration(minute) * time.Minute)
			plan.PauseTo = plan.PauseFrom.Add(10 * time.Minute)
			plan.HistoryEnd = phaseStart
			t.Logf("%s disconnects at %s and reconnects at %s", agents[i].Name, plan.PauseFrom, plan.PauseTo)
		}
	}
	active := startLoad(ctx, agents, func(i int) hostmetricstest.Load { return plans[i] })
	ingestLoad := startErrorLoad(ctx, ingestClients, ingestFixtures, errorEvery)
	defer func() { finishLoad(t, cancel, active) }()
	sleepUntil(t, measureStart)
	metrics := combinedMeasurements{start: measureStart, end: end}
	restartAt := phaseStart.Add(30 * time.Minute)
	var excludedFrom, excludedTo time.Time
	process := 1
	var sslDone <-chan struct{}
	var backupRuns []string
	for at := measureStart; !at.After(end); at = at.Add(10 * time.Second) {
		sleepUntil(t, at)
		body := h.Do(h.Client(), http.MethodGet, hubtest.API+"/self/metrics", nil, "Authorization", "Bearer "+combinedToken).Want(t, 200, "").Body
		sample := readCombinedSample(t, string(body), h.Dir, at, process)
		metrics.observe(sample, inWindow(at, excludedFrom, excludedTo))
		if at.Equal(measureStart) && maximum {
			sslDone = startMaximumSSL(t, h, admin, groups, ports)
		}
		if at.Equal(measureStart.Add(5 * time.Minute)) {
			for _, job := range backupJobs {
				backupRuns = append(backupRuns, job.start(t))
			}
		}
		if maximum && at.Equal(restartAt) {
			excludedFrom = c.Now()
			h.Stop()
			h.StartReady(45 * time.Second)
			excludedTo = c.Now().Add(time.Minute)
			process++
			t.Logf("hub restarted at %s, writer, latency and drift exclusions end at %s", excludedFrom, excludedTo)
		}
		if at.Minute()%10 == 0 && at.Second() == 0 {
			t.Logf("%s RSS %.0f bytes, queue %.0f, WAL %d bytes", at.Format(time.RFC3339), sample.rss, sample.queue, sample.wal)
		}
	}
	if sslDone != nil {
		<-sslDone
	}
	for i, job := range backupJobs {
		job.await(t, backupRuns[i])
	}
	finishLoad(t, cancel, active)
	active = nil
	h.Stop()
	ingest := collectErrorLoad(ingestLoad)
	ingest = slices.DeleteFunc(ingest, func(s ingestSample) bool {
		return !inWindow(s.started, measureStart, end) || inWindow(s.started, excludedFrom, excludedTo)
	})
	reportIngest(t, "combined", ingest, false, true)
	latencies := collectProfileAcks(t, agents, measureStart, end, excludedFrom, excludedTo)
	falseIncidents := profileIncidents(t, h.Dir, phaseStart, end, agents, plans)
	metrics.report(t, maximum, len(latencies), nearestRank99(latencies), falseIncidents)
}

func sleepUntil(t *testing.T, at time.Time) {
	t.Helper()
	if err := clock.Real().Sleep(t.Context(), time.Until(at)); err != nil {
		t.Fatal(err)
	}
}

func inWindow(at, from, to time.Time) bool { return !at.Before(from) && at.Before(to) }

func combinedHub(t *testing.T, roots, botURL string) *hubtest.Hub {
	t.Helper()
	ssd := os.Getenv("WATCHET_PROFILE_SSD_DIR")
	if ssd == "" {
		t.Fatal("set WATCHET_PROFILE_SSD_DIR to a writable directory on the SSD")
	}
	path, err := filepath.Abs(ssd)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.MkdirTemp(path, "watchet-stage3-")
	if err != nil {
		t.Fatal(err)
	}
	h := hubtest.New(t, "watchet-sitestest")
	name := fmt.Sprintf("watchet-stage3-%d", os.Getpid())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "docker", "rm", "-f", name).Run()
		t.Logf("Profile data directory retained at %s", data)
	})
	h.Env = []string{
		"WATCHET_PROFILE_CONTAINER=" + name, "WATCHET_PROFILE_DATA=" + data, "WATCHET_PROFILE_BINARY=" + h.Binary,
		"WATCHET_PROFILE_ROOTS=" + roots, "WATCHET_TEST_EGRESS_LOOPBACK=1", "WATCHET_TEST_HOSTS=example.com=127.0.0.1",
		"WATCHET_MIN_FREE_MB=512", "WATCHET_BACKUP_MIN_FREE_GB=1",
		"WATCHET_TELEGRAM_API_URL=" + botURL, "WATCHET_METRICS_TOKEN=" + combinedToken,
	}
	h.Binary, h.Dir = "./container.sh", data
	return h
}

func setupCombinedWorkspace(t *testing.T, h *hubtest.Hub, admin *http.Client, index int) combinedWorkspace {
	t.Helper()
	slug := "combined-" + strconv.Itoa(index)
	var w struct{ ID string }
	h.Do(admin, http.MethodPost, hubtest.API+"/workspaces", map[string]string{"name": slug, "slug": slug}).Want(t, 201, "").Decode(t, &w)
	h.Do(admin, http.MethodPatch, hubtest.API+"/workspaces/"+w.ID+"/limits", map[string]bool{"allow_private_targets": true},
		"X-Watchet-Confirm", h.Confirm(admin, hubtest.Password, "workspace.limits", w.ID)).Want(t, 200, "")
	base := hubtest.API + "/w/" + slug
	h.Do(admin, http.MethodPost, base+"/channels", map[string]any{"name": "Ops", "type": "telegram", "config": map[string]any{
		"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZcombined", "chat_id": -1001,
	}}).Want(t, 201, "")
	return combinedWorkspace{base: base}
}

func combinedCertificates(t *testing.T, handler http.Handler, n int) ([]int, string) {
	t.Helper()
	ports := make([]int, 0, n)
	var certs []byte
	for range n {
		server := httptest.NewTLSServer(handler)
		t.Cleanup(server.Close)
		_, port, err := net.SplitHostPort(server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		value, err := strconv.Atoi(port)
		if err != nil {
			t.Fatal(err)
		}
		ports = append(ports, value)
		certs = append(certs, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})...)
	}
	path := filepath.Join(t.TempDir(), "combined-roots.pem")
	if err := os.WriteFile(path, certs, 0o600); err != nil {
		t.Fatal(err)
	}
	return ports, path
}

func createProfileSSL(t *testing.T, h *hubtest.Hub, admin *http.Client, groups []combinedWorkspace, ports []int) {
	t.Helper()
	for i, port := range ports {
		h.Do(admin, http.MethodPost, groups[i/20].base+"/ssl", map[string]any{"host": "example.com", "port": port}).Want(t, 201, "")
	}
}

// The maximum phase creates SSL targets after the baseline scrape. Concurrent
// scraping captures their first check while the fixture is still being created.
func startMaximumSSL(t *testing.T, h *hubtest.Hub, admin *http.Client, groups []combinedWorkspace, ports []int) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i, port := range ports {
			res, err := h.Request(t.Context(), admin, http.MethodPost, groups[i/20].base+"/ssl", map[string]any{"host": "example.com", "port": port})
			if err != nil || res.Status != 201 {
				t.Errorf("SSL fixture %d: HTTP %d, %v", i, res.Status, err)
				return
			}
		}
	}()
	return done
}

func collectProfileAcks(t *testing.T, agents []*hostmetricstest.FakeAgent, from, to, excludedFrom, excludedTo time.Time) []time.Duration {
	t.Helper()
	var latencies []time.Duration
	for _, a := range agents {
		for _, reply := range a.Replies() {
			if reply.Replay || reply.Code != "" || !inWindow(reply.At, from, to) || inWindow(reply.At, excludedFrom, excludedTo) {
				continue
			}
			latencies = append(latencies, reply.Latency)
		}
	}
	slices.Sort(latencies)
	return latencies
}

func profileIncidents(t *testing.T, dir string, start, end time.Time, agents []*hostmetricstest.FakeAgent, plans []hostmetricstest.Load) int {
	t.Helper()
	unexpected := 0
	err := db.Inspect(t.Context(), filepath.Join(dir, "watchet.db"), func(ctx context.Context, q db.Querier) error {
		rows, err := q.QueryContext(ctx, `SELECT source_type,source_id,kind,cause,started_ms FROM incidents
 WHERE started_ms>=? AND started_ms<? ORDER BY started_ms`, start.UnixMilli(), end.UnixMilli())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var source, id, kind, cause string
			var timestamp int64
			if err := rows.Scan(&source, &id, &kind, &cause, &timestamp); err != nil {
				return err
			}
			at := time.UnixMilli(timestamp)
			index := slices.IndexFunc(agents, func(a *hostmetricstest.FakeAgent) bool { return a.ServerID == id })
			allowed := source == "server" && kind == "server_offline" && index >= 0 && inWindow(at, plans[index].PauseFrom, plans[index].PauseTo)
			// The ingest load opens a genuine new-issue incident for each fixture group in each profile project.
			allowed = allowed || source == "error_project" && kind == "error_new_issue"
			if !allowed {
				unexpected++
				t.Logf("unexpected incident %s %s %s at %s: %s", source, id, kind, at, cause)
			}
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return unexpected
}
