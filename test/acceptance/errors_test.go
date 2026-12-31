//go:build itest

package acceptance

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/errtrack"
	"github.com/watchet-dev/watchet/test/errtracktest"
	"github.com/watchet-dev/watchet/test/hubtest"
)

const errorFixtures = "../../internal/hub/errtrack/testdata/sentry"

func errorProject(t *testing.T, a alertHub, base, name string, fields map[string]any) (errtrack.Project, errtracktest.Client) {
	t.Helper()
	if fields == nil {
		fields = map[string]any{}
	}
	fields["name"] = name
	var project errtrack.Project
	a.h.Do(a.admin, "POST", base+"/errors/projects", fields).Want(t, 201, "").Decode(t, &project)
	return project, errtracktest.Client{HTTP: a.h.Client(), Hub: a.h.Origin, Project: project.IntID, Key: project.PublicKey}
}

func errorFixture(t *testing.T, name string) errtracktest.Fixture {
	t.Helper()
	f, err := errtracktest.Load(errorFixtures, name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func ingest(t *testing.T, c errtracktest.Client, endpoint string, body []byte, opts errtracktest.Options, status int) errtracktest.Result {
	t.Helper()
	out, err := c.Send(t.Context(), endpoint, body, opts)
	if err != nil || out.Status != status {
		t.Fatalf("ingest %d %s (%v), want %d", out.Status, out.Body, err, status)
	}
	return out
}

func errorIssues(t *testing.T, a alertHub, project string) []errtrack.Issue {
	t.Helper()
	var page struct{ Items []errtrack.Issue }
	a.h.Do(a.admin, "GET", a.base+"/errors/issues?status=all&project="+project, nil).Want(t, 200, "").Decode(t, &page)
	return page.Items
}

func errorUsage(t *testing.T, a alertHub, project string) errtrack.ProjectDetail {
	t.Helper()
	var detail errtrack.ProjectDetail
	a.h.Do(a.admin, "GET", a.base+"/errors/projects/"+project, nil).Want(t, 200, "").Decode(t, &detail)
	return detail
}

func TestS4_A1_ReplaySDKCaptures(t *testing.T) {
	a := alertingHub(t)
	p, php := errorProject(t, a, a.base, "Laravel", nil)
	f := errorFixture(t, "laravel-boom")
	opts := errtracktest.Options{Encoding: f.Encoding, ContentType: f.ContentType}
	result := ingest(t, php, f.Endpoint, f.Body, opts, 200)
	var r struct{ ID string }
	if err := json.Unmarshal(result.Body, &r); err != nil || r.ID != f.EventID {
		t.Fatalf("response ID %q, want %q (%v)", r.ID, f.EventID, err)
	}
	var golden errtrack.Event
	if err := json.Unmarshal(mustRead(t, filepath.Join(errorFixtures, "laravel-boom", "expected.json")), &golden); err != nil {
		t.Fatal(err)
	}
	issues := errorIssues(t, a, p.ID)
	if len(issues) != 1 || issues[0].Status != "unresolved" || issues[0].Title != golden.Title || issues[0].Culprit != golden.Culprit {
		t.Fatalf("Laravel issues %+v", issues)
	}
	path := a.base + "/errors/issues/" + issues[0].ID + "/events"
	var list struct{ Items []errtrack.EventItem }
	a.h.Do(a.admin, "GET", path, nil).Want(t, 200, "").Decode(t, &list)
	if len(list.Items) != 1 || list.Items[0].ID != f.EventID {
		t.Fatalf("Laravel event list %+v", list)
	}
	var stored errtrack.EventDetail
	a.h.Do(a.admin, "GET", path+"/"+list.Items[0].ID, nil).Want(t, 200, "").Decode(t, &stored)
	got, _ := json.Marshal(stored.Exceptions)
	want, _ := json.Marshal(golden.Exceptions)
	if !bytes.Equal(got, want) {
		t.Fatalf("stored exception frames differ from the capture")
	}
	a.bot.await(t, 10*time.Second)
	for range 50 {
		body, err := f.WithID(errtracktest.ID())
		if err != nil {
			t.Fatal(err)
		}
		ingest(t, php, f.Endpoint, body, opts, 200)
	}
	issues = errorIssues(t, a, p.ID)
	usage := errorUsage(t, a, p.ID).Usage
	if len(issues) != 1 || issues[0].EventCount != 51 || usage.Events != 50 {
		t.Fatalf("Laravel replay issue/usage %+v %+v", issues, usage)
	}
	a.bot.quiet(t, time.Second)
	p, browser := errorProject(t, a, a.base, "Browser", nil)
	f = errorFixture(t, "browser-typeerror")
	ingest(t, browser, f.Endpoint, f.Body, errtracktest.Options{KeySource: "query", Origin: "https://browser.example", ContentType: "text/plain"}, 200)
	a.bot.await(t, 10*time.Second)
	webIssues := errorIssues(t, a, p.ID)
	if len(webIssues) != 1 || webIssues[0].ID == issues[0].ID {
		t.Fatalf("browser issue groups %+v", webIssues)
	}
	f = errorFixture(t, "store-legacy")
	ingest(t, browser, f.Endpoint, f.Body, errtracktest.Options{ContentType: f.ContentType}, 200)
	if issues := errorIssues(t, a, p.ID); len(issues) != 2 {
		t.Fatalf("store issue groups %+v", issues)
	}
}

func TestS4_A2_RegressionAndRelease(t *testing.T) {
	a := alertingHub(t)
	p, c := errorProject(t, a, a.base, "Regression", nil)
	put := func(release string, ts float64) {
		t.Helper()
		e := errtracktest.Event{
			Message: "release test", Level: "error", Release: release,
			Timestamp: ts, Fingerprint: []string{"release-test"},
		}
		ingest(t, c, "envelope", e.Envelope(), errtracktest.Options{}, 200)
	}
	put("r1", 0)
	a.bot.await(t, 10*time.Second)
	path := a.base + "/errors/issues/" + errorIssues(t, a, p.ID)[0].ID
	resolve := func(next bool) {
		t.Helper()
		a.h.Do(a.admin, "PATCH", path, map[string]any{"status": "resolved", "in_next_release": next}).Want(t, 200, "")
	}
	check := func(status string, regressions int64) {
		t.Helper()
		var issue errtrack.Issue
		a.h.Do(a.admin, "GET", path, nil).Want(t, 200, "").Decode(t, &issue)
		if issue.Status != status || issue.RegressionCount != regressions {
			t.Fatalf("issue %s regressions=%d, want %s/%d", issue.Status, issue.RegressionCount, status, regressions)
		}
	}
	resolve(false)
	put("r1", 0)
	check("unresolved", 1)
	a.bot.await(t, 10*time.Second)
	resolve(true)
	put("r1", 0)
	put("", 0)
	check("resolved", 1)
	a.bot.quiet(t, time.Second)
	put("r2", 0)
	check("unresolved", 2)
	a.bot.await(t, 10*time.Second)
	resolve(false)
	put("r2", float64(time.Now().Add(-2*time.Hour).Unix()))
	check("resolved", 2)
	a.bot.quiet(t, time.Second)
}

func TestS4_A4_S4_4_PrivacyCanaries(t *testing.T) {
	a := alertingHub(t)
	p, c := errorProject(t, a, a.base, "Privacy", map[string]any{"keep_extra": true})
	f := errorFixture(t, "laravel-private")
	ingest(t, c, f.Endpoint, f.Body, errtracktest.Options{Encoding: f.Encoding, ContentType: f.ContentType}, 200)
	a.bot.await(t, 10*time.Second)
	const payload = `{
		"level":"error","message":"charge 4111-1111-1111-1111",
		"exception":{"values":[{"type":"kind user@type.example 203.0.113.12","value":"test exception"}]},
		"transaction":"task user@culprit.example 203.0.113.13","environment":"user@env.example 203.0.113.14",
		"release":"user@release.example 203.0.113.15","user":{"id":"test-user","email":"canary-user@example.test","ip_address":"198.51.100.37"},
		"request":{"headers":{"Cookie":"canary-cookie-value","Authorization":"Bearer canary-bearer-value"},"data":"canary-request-data"},
		"extra":{"password":"canary-extra-password"},
		"breadcrumbs":{"values":[{"message":"fixture","data":{"token":"canary-breadcrumb-token"}}]}
	}`
	ingest(t, c, "envelope", errtracktest.Pack(errtracktest.ID(), []byte(payload)), errtracktest.Options{}, 200)
	a.bot.await(t, 10*time.Second)
	private := [][]byte{
		[]byte("synthetic-cookie"), []byte("synthetic-authorization"), []byte("synthetic-password"), []byte("fixture@example.test"),
		[]byte("4111-1111-1111-1111"), []byte("canary-user@example.test"), []byte("198.51.100.37"),
		[]byte("canary-cookie-value"), []byte("canary-bearer-value"), []byte("canary-request-data"),
		[]byte("canary-extra-password"), []byte("canary-breadcrumb-token"),
	}
	alertOnly := [][]byte{
		[]byte("user@type.example"), []byte("203.0.113.12"), []byte("user@culprit.example"), []byte("203.0.113.13"),
		[]byte("user@env.example"), []byte("203.0.113.14"), []byte("user@release.example"), []byte("203.0.113.15"),
	}
	refuseCanaries(t, "hub logs", []byte(a.h.Logs()), private...)
	texts, _ := a.bot.snapshot()
	refuseCanaries(t, "Telegram messages", []byte(strings.Join(texts, "\n")), append(append([][]byte{}, private...), alertOnly...)...)
	events := 0
	sawTruncated := false
	dbQuery(t, a.h.Dir, func(ctx context.Context, q db.Querier) error {
		rows, err := q.QueryContext(ctx, "SELECT data FROM error_events WHERE project_id=?", p.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var encoded []byte
			if err := rows.Scan(&encoded); err != nil {
				return err
			}
			z, err := gzip.NewReader(bytes.NewReader(encoded))
			if err != nil {
				return err
			}
			plain, err := io.ReadAll(io.LimitReader(z, 64<<10))
			_ = z.Close()
			if err != nil {
				return err
			}
			refuseCanaries(t, "event data", plain, private...)
			sawTruncated = sawTruncated || bytes.Contains(plain, []byte("198.51.100.0"))
			events++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		var incidents string
		if err := q.QueryRowContext(ctx, "SELECT coalesce(group_concat(cause || ' ' || last_reason || ' ' || source_name || ' ' || url || ' ' || dedupe_key),'') FROM incidents WHERE source_id=?", p.ID).Scan(&incidents); err != nil {
			return err
		}
		refuseCanaries(t, "incidents", []byte(incidents), append(append([][]byte{}, private...), alertOnly...)...)
		return nil
	})
	for _, name := range []string{"watchet.db", "watchet.db-wal"} {
		refuseCanaries(t, name, mustRead(t, filepath.Join(a.h.Dir, name)), private...)
	}
	if events != 2 || !sawTruncated {
		t.Fatalf("privacy stored events=%d truncated=%v", events, sawTruncated)
	}
}

func TestS4_A5_AbuseIsolatedByProject(t *testing.T) {
	a := alertingHub(t)
	a.h.Stop()
	const token = "stage4-fixture-metrics-token-key"
	a.h.Env = append(a.h.Env, "WATCHET_METRICS_TOKEN="+token)
	a.h.StartReady(5 * time.Second)
	p, bad := errorProject(t, a, a.base, "Load", map[string]any{"max_issues": 10})
	w := createWorkspace(a.h, a.admin, "healthy-errors")
	base := api + "/w/" + w.Slug
	other, good := errorProject(t, a, base, "Healthy", nil)
	large := errtracktest.Event{Message: strings.Repeat("x", (1<<20)-256)}.Envelope()
	// A stored gzip member makes the wire load close to 1 MiB. A second,
	// compressed member takes the decoded stream past 5 MiB.
	const wirePrefix = (1 << 20) - (16 << 10)
	var compressed bytes.Buffer
	storedMember, err := gzip.NewWriterLevel(&compressed, gzip.NoCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(storedMember, strings.Repeat("z", wirePrefix)); err != nil {
		t.Fatal(err)
	}
	if err := storedMember.Close(); err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(&compressed)
	if _, err := io.WriteString(z, strings.Repeat("z", (5<<20)+1-wirePrefix)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if compressed.Len() > 1<<20 {
		t.Fatalf("compression fixture size %d exceeds the wire limit", compressed.Len())
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var wg sync.WaitGroup
	var statuses [8]map[int]int
	failures := make(chan error, len(statuses))
	for worker := range statuses {
		statuses[worker] = map[int]int{}
		wg.Go(func() {
			tick := time.NewTicker(200 * time.Millisecond)
			defer tick.Stop()
			for n := worker; ; n++ {
				select {
				case <-tick.C:
				case <-ctx.Done():
					return
				}
				var result errtracktest.Result
				var err error
				switch n % 4 {
				case 0:
					body := errtracktest.Event{Level: "error", Fingerprint: []string{fmt.Sprintf("%d/%d", worker, n)}}.Envelope()
					result, err = bad.Send(ctx, "envelope", body, errtracktest.Options{})
				case 1:
					result, err = bad.Send(ctx, "envelope", large, errtracktest.Options{})
				case 2:
					result, err = bad.Request(ctx, "POST", "envelope", bytes.NewReader(compressed.Bytes()), int64(compressed.Len()), errtracktest.Options{Encoding: "gzip"})
				case 3:
					result, err = bad.Send(ctx, "envelope", []byte("invalid"), errtracktest.Options{})
				}
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					failures <- fmt.Errorf("load request: %w", err)
					return
				}
				if !slices.Contains([]int{200, 400, 413, 429}, result.Status) {
					failures <- fmt.Errorf("load request got HTTP %d", result.Status)
					return
				}
				statuses[worker][result.Status]++
			}
		})
	}
	defer func() { cancel(); wg.Wait() }()
	start := time.Now()
	// The default budget (60 a minute, burst 120) runs out within seconds, so 15 s reaches every outcome.
	const window = 15
	lastRate, flushes := int64(0), 0
	for step := range window {
		if err := clock.Real().Sleep(t.Context(), time.Until(start.Add(time.Duration(step)*time.Second))); err != nil {
			t.Fatal(err)
		}
		out := ingest(t, good, "envelope", errtracktest.Event{
			Message: "healthy", Level: "error",
			Fingerprint: []string{fmt.Sprintf("healthy-%d", step%2)},
		}.Envelope(), errtracktest.Options{}, 200)
		if out.Latency > 2*time.Second {
			t.Errorf("healthy ingest took %s", out.Latency)
		}
		a.h.Do(a.h.Client(), "GET", api+"/health", nil).Want(t, 200, "")
		m := a.h.Do(a.h.Client(), "GET", api+"/self/metrics", nil, "Authorization", "Bearer "+token).Want(t, 200, "")
		queue, queueSamples := 0, 0
		for _, line := range strings.Split(string(m.Body), "\n") {
			if strings.HasPrefix(line, "watchet_db_write_queue{") {
				var n int
				_, value, _ := strings.Cut(line, " ")
				if _, err := fmt.Sscanf(value, "%d", &n); err != nil {
					t.Fatal(err)
				}
				queue += n
				queueSamples++
			}
		}
		if queueSamples == 0 {
			t.Fatal("missing write queue metric")
		}
		if queue > 50 {
			t.Errorf("write queue %d", queue)
		}
		drops := errorUsage(t, a, p.ID).Dropped.Rate
		if drops != lastRate {
			flushes++
			lastRate = drops
		}
	}
	if err := clock.Real().Sleep(t.Context(), time.Until(start.Add(window*time.Second))); err != nil {
		t.Fatal(err)
	}
	cancel()
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	total := map[int]int{}
	for _, byStatus := range statuses {
		for status, n := range byStatus {
			total[status] += n
		}
	}
	t.Logf("load statuses %v, observed rate-drop flushes %d", total, flushes)
	if flushes > 1 || total[429] == 0 || total[200] == 0 || total[413] == 0 || total[400] == 0 {
		t.Fatalf("load did not exercise all outcomes within one flush: %v, %d", total, flushes)
	}
	if aRows := errorUsage(t, a, p.ID).Usage.Issues; aRows > 11 {
		t.Errorf("load project kept %d issues", aRows)
	}
	// Each healthy group stays below the 50-row trim so every event must be retained.
	var ledger, count, stored int
	dbQuery(t, a.h.Dir, func(ctx context.Context, q db.Querier) error {
		return q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM error_event_ids WHERE project_id=?),
			(SELECT sum(event_count) FROM error_issues WHERE project_id=?),
			(SELECT count(*) FROM error_events WHERE project_id=?)`, other.ID, other.ID, other.ID).Scan(&ledger, &count, &stored)
	})
	if ledger != window || count != window || stored != window {
		t.Fatalf("healthy ledger=%d count=%d stored=%d", ledger, count, stored)
	}
}

func TestS4_A6_ProjectAndWorkspaceLifecycle(t *testing.T) {
	a := alertingHub(t)
	w := createWorkspace(a.h, a.admin, "error-lifecycle")
	base := api + "/w/" + w.Slug
	confirm := func(action, id string) string {
		return a.h.Confirm(a.admin, hubtest.Password, action, id)
	}
	a.h.Do(a.admin, "PATCH", api+"/workspaces/"+w.ID+"/limits", map[string]any{
		"limits": map[string]int{"error_projects": 1},
	}, "X-Watchet-Confirm", confirm("workspace.limits", w.ID)).Want(t, 200, "")
	p, old := errorProject(t, a, base, "Lifecycle", nil)
	projectPath := base + "/errors/projects/" + p.ID
	a.h.Do(a.admin, "POST", base+"/errors/projects", map[string]string{"name": "Over quota"}).Want(t, 409, "quota_exceeded")
	var rotated errtrack.Project
	a.h.Do(a.admin, "POST", projectPath+"/rotate-key", nil, "X-Watchet-Confirm", confirm("errors.rotate_key", p.ID)).Want(t, 200, "").Decode(t, &rotated)
	newKey := old
	newKey.Key = rotated.PublicKey
	post := func(c errtracktest.Client, status int) {
		t.Helper()
		ingest(t, c, "envelope", errtracktest.Event{Message: "lifecycle", User: map[string]any{"id": "sample-user"}}.Envelope(), errtracktest.Options{}, status)
	}
	post(old, 403)
	post(newKey, 200)
	for _, paused := range []bool{true, false} {
		a.h.Do(a.admin, "PATCH", projectPath, map[string]bool{"paused": paused}).Want(t, 200, "")
		status := 200
		if paused {
			status = 429
		}
		post(newKey, status)
	}
	for _, action := range []string{"suspend", "resume"} {
		a.h.Do(a.admin, "POST", api+"/workspaces/"+w.ID+"/"+action, nil, "X-Watchet-Confirm", confirm("workspace."+action, w.ID)).Want(t, 200, "")
		status := 200
		if action == "suspend" {
			status = 403
		}
		post(newKey, status)
	}
	var is struct{ Items []errtrack.Issue }
	a.h.Do(a.admin, "GET", base+"/errors/issues", nil).Want(t, 200, "").Decode(t, &is)
	a.h.Do(a.admin, "DELETE", projectPath, nil, "X-Watchet-Confirm", confirm("errors.delete", p.ID)).Want(t, 204, "")
	post(newKey, 403)
	a.h.Do(a.admin, "GET", projectPath, nil).Want(t, 404, "not_found")
	a.h.Do(a.admin, "GET", base+"/errors/issues/"+is.Items[0].ID, nil).Want(t, 404, "not_found")
	var projects struct{ Items []errtrack.Project }
	a.h.Do(a.admin, "GET", base+"/errors/projects", nil).Want(t, 200, "").Decode(t, &projects)
	if len(projects.Items) != 0 {
		t.Fatalf("deleted project in list %+v", projects.Items)
	}
	replacement, c := errorProject(t, a, base, "Replacement", nil)
	runErrorsMaintenance(t, a)
	assertErrorsPurged(t, a, p.ID, is.Items[0].ID)
	post(c, 200)
	a.h.Do(a.admin, "GET", base+"/errors/issues", nil).Want(t, 200, "").Decode(t, &is)
	a.h.Do(a.admin, "POST", api+"/workspaces/"+w.ID+"/delete", nil, "X-Watchet-Confirm", confirm("workspace.delete", w.ID)).Want(t, 200, "")
	a.h.Stop()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(a.h.Dir, "watchet.db"), Clock: clock.Real()})
	if err != nil {
		t.Fatal(err)
	}
	err = d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), "UPDATE workspaces SET purge_at=? WHERE id=?", tx.Now().UnixMilli()-1, w.ID)
		return err
	})
	closeErr := d.Close(t.Context())
	if err != nil || closeErr != nil {
		t.Fatalf("due workspace fixture %v %v", err, closeErr)
	}
	a.h.StartReady(5 * time.Second)
	runErrorsMaintenance(t, a)
	assertErrorsPurged(t, a, replacement.ID, is.Items[0].ID)
}

func runErrorsMaintenance(t *testing.T, a alertHub) {
	t.Helper()
	awaitHourlyMetrics(t, a)
	a.h.Do(a.admin, "POST", api+"/t-alert/maintenance", nil).Want(t, 204, "")
}

// awaitHourlyMetrics waits until the hub has rolled up every metric minute of the previous hour. Until then, in the
// first minute and a half of each hour, the hourly job fails with pending minutes and the test endpoint answers 500;
// the hub's own run at :05 never meets them.
func awaitHourlyMetrics(t *testing.T, a alertHub) {
	t.Helper()
	if left := time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)); left < 10*time.Second {
		time.Sleep(left) // the hour must not turn between this check and the run
	}
	want := time.Now().Truncate(time.Hour).Add(-time.Minute).Unix()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		var done int64
		dbQuery(t, a.h.Dir, func(ctx context.Context, q db.Querier) error {
			return q.QueryRowContext(ctx, "SELECT minute_done FROM metrics_state WHERE id=1").Scan(&done)
		})
		if done >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("metric minutes done up to %d, want %d", done, want)
		}
		time.Sleep(time.Second)
	}
}

func assertErrorsPurged(t *testing.T, a alertHub, project, issue string) {
	t.Helper()
	dbQuery(t, a.h.Dir, func(ctx context.Context, q db.Querier) error {
		var n int
		err := q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM error_projects WHERE id=?)
			+(SELECT count(*) FROM error_issues WHERE project_id=?)
			+(SELECT count(*) FROM error_events WHERE project_id=?)
			+(SELECT count(*) FROM error_event_ids WHERE project_id=?)
			+(SELECT count(*) FROM error_project_counts_1h WHERE project_id=?)
			+(SELECT count(*) FROM error_counts_1h WHERE issue_id=?)
			+(SELECT count(*) FROM error_user_hashes WHERE issue_id=?)`, project, project, project, project, project, issue, issue).Scan(&n)
		if n != 0 {
			return fmt.Errorf("%d error rows survived purge", n)
		}
		return err
	})
}

func TestS4_A7_EncodingAndCORS(t *testing.T) {
	a := alertingHub(t)
	const origin = "https://allowed.example"
	p, c := errorProject(t, a, a.base, "CORS", map[string]any{"allowed_origins": []string{origin}})
	preflight, err := c.Request(t.Context(), http.MethodOptions, "envelope", nil, 0, errtracktest.Options{Origin: origin})
	if err != nil || preflight.Status != 204 || len(preflight.Body) != 0 {
		t.Fatalf("preflight %+v %v", preflight, err)
	}
	f := errorFixture(t, "browser-message")
	denied := ingest(t, c, f.Endpoint, f.Body, errtracktest.Options{Origin: "https://denied.example"}, 403)
	for _, response := range []errtracktest.Result{preflight, denied} {
		for name, want := range map[string]string{
			"Access-Control-Allow-Origin":      "*",
			"Access-Control-Allow-Methods":     "POST, OPTIONS",
			"Access-Control-Allow-Headers":     "content-type, content-encoding, x-sentry-auth, authorization, sentry-trace, baggage",
			"Access-Control-Expose-Headers":    "retry-after",
			"Access-Control-Max-Age":           "86400",
			"Access-Control-Allow-Credentials": "",
		} {
			if got := response.Header.Get(name); got != want {
				t.Errorf("HTTP %d %s = %q, want %q", response.Status, name, got, want)
			}
		}
	}
	var prior errtrack.Event
	for _, encoding := range []string{"gzip", "deflate", "identity"} {
		id := errtracktest.ID()
		body, err := f.WithID(id)
		if err != nil {
			t.Fatal(err)
		}
		ingest(t, c, f.Endpoint, body, errtracktest.Options{Origin: origin, Encoding: encoding}, 200)
		issue := errorIssues(t, a, p.ID)[0]
		var detail errtrack.EventDetail
		a.h.Do(a.admin, "GET", a.base+"/errors/issues/"+issue.ID+"/events/"+id, nil).Want(t, 200, "").Decode(t, &detail)
		// Replays have new SDK IDs and receipt times. A capture outside the timestamp
		// window also uses its receipt time as the event time.
		event := detail.Event
		event.ID, event.TS, event.Received = "", 0, 0
		event.IssueID = detail.IssueID
		if prior.IssueID != "" && !reflect.DeepEqual(event, prior) {
			t.Fatalf("encoded replay changed event fields for %s", encoding)
		}
		prior = event
	}
	ingest(t, c, f.Endpoint, f.Body, errtracktest.Options{Encoding: "br"}, 415)
	ingest(t, c, f.Endpoint, bytes.Repeat([]byte("x"), (5<<20)+1), errtracktest.Options{Encoding: "gzip"}, 413)
	assertEarlyIngestRefusal(t, c, f.Endpoint)
	if usage := errorUsage(t, a, p.ID).Usage; usage.Events != 3 {
		t.Fatalf("transport kept %+v", usage)
	}
}

func assertEarlyIngestRefusal(t *testing.T, c errtracktest.Client, endpoint string) {
	t.Helper()
	hub, err := url.Parse(c.Hub)
	if err != nil {
		t.Fatal(err)
	}
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(t.Context(), "tcp", hub.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	// Send only headers. The server must reject the declared length without waiting for any body bytes.
	if _, err := fmt.Fprintf(conn, "POST /api/%d/%s/ HTTP/1.1\r\nHost: %s\r\nContent-Length: %d\r\n\r\n",
		c.Project, endpoint, hub.Host, (1<<20)+1); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized request returned %d", response.StatusCode)
	}
}

func TestS4_5_SIGTERMDrainsIngest(t *testing.T) {
	t.Parallel()
	for _, sendOver := range []time.Duration{2 * time.Second, 8 * time.Second} {
		t.Run(sendOver.String(), func(t *testing.T) {
			a := alertingHub(t)
			p, c := errorProject(t, a, a.base, "Shutdown", nil)
			body := errtracktest.Event{Message: "shutdown report"}.Envelope()
			reader, writer := io.Pipe()
			defer reader.Close()
			defer writer.Close()
			answer := make(chan errtracktest.Result, 1)
			go func() {
				r, _ := c.Request(t.Context(), http.MethodPost, "envelope", reader, int64(len(body)), errtracktest.Options{})
				answer <- r
			}()
			start := time.Now()
			if _, err := writer.Write(body[:len(body)/2]); err != nil {
				t.Fatal(err)
			}
			go func() {
				if clock.Real().Sleep(t.Context(), time.Until(start.Add(sendOver))) == nil {
					_, _ = writer.Write(body[len(body)/2:])
				}
				_ = writer.Close()
			}()
			if err := clock.Real().Sleep(t.Context(), time.Until(start.Add(time.Second))); err != nil {
				t.Fatal(err)
			}
			a.h.Signal(syscall.SIGTERM)
			exited := a.h.Wait(10 * time.Second)
			var res errtracktest.Result
			select {
			case res = <-answer:
			case <-time.After(3 * time.Second):
				t.Fatal("request outlived the shutdown window")
			}
			var stored int
			dbQuery(t, a.h.Dir, func(ctx context.Context, q db.Querier) error {
				return q.QueryRowContext(ctx, "SELECT count(*) FROM error_events WHERE project_id=?", p.ID).Scan(&stored)
			})
			if sendOver == 2*time.Second && (res.Status != 200 || stored != 1 || exited != 0) ||
				sendOver == 8*time.Second && (res.Status == 200 || stored != 0) {
				t.Fatalf("shutdown %s status=%d stored=%d exit=%d", sendOver, res.Status, stored, exited)
			}
		})
	}
}
