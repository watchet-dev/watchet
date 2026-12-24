package errtrack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http/httptest"
	"net/netip"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func sendEvent(f ingestTest, project int, n int, props string) *httptest.ResponseRecorder {
	key := testKey
	if project == 2 {
		key = testKey2
	}
	body := fmt.Sprintf(`{"event_id":"%032x"%s}`, n, props)
	path := fmt.Sprintf("/api/%d/store/?sentry_key=%s", project, key)
	return f.req("POST", path, strings.NewReader(body), nil)
}

func scalar(t *testing.T, f ingestTest, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := f.db.Reader().QueryRowContext(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestS4_NRM_3_S4_ISS_2_LaravelEnvelopeResend(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	body, err := os.ReadFile("testdata/sentry/laravel-boom/body.bin")
	if err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"Content-Encoding": "gzip"}
	const id = "7269c3a88e5d454e9583b8e556ee40df"
	for range 2 {
		out := f.req("POST", validPath, bytes.NewReader(body), headers)
		if out.Code != 200 || !strings.Contains(out.Body.String(), id) {
			t.Fatalf("ingest returned %d %s, want 200 and %s", out.Code, out.Body.String(), id)
		}
	}
	if rows, count := scalar(t, f, "SELECT count(*) FROM error_events"),
		scalar(t, f, "SELECT event_count FROM error_issues WHERE project_id='home'"); rows != 1 || count != 1 {
		t.Fatalf("resend left %d event rows and event_count=%d, want one of each", rows, count)
	}
}

func TestS4_NRM_3_EnvelopeEventIDPrecedence(t *testing.T) {
	t.Parallel()
	const headerID = "11111111111111111111111111111111"
	const payloadID = "22222222222222222222222222222222"
	const header = `{"event_id":"11111111-1111-1111-1111-111111111111"}` + "\n"
	for _, tc := range []struct {
		name, body              string
		headerRows, payloadRows int64
	}{
		{"invalid first ID", item("attachment", "", true) + item("event", `{"event_id":123}`, true) + item("event", "{}", true), 1, 0},
		{"valid first ID", item("event", `{"event_id":"`+payloadID+`"}`, true) + item("event", "{}", true), 0, 1},
		{"invalid first item", item("event", "[]", true) + item("event", "{}", true), 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ingestFixture(t)
			out := f.req("POST", validPath, strings.NewReader(header+tc.body), nil)
			if out.Code != 200 {
				t.Fatalf("ingest returned %d", out.Code)
			}
			for id, want := range map[string]int64{headerID: tc.headerRows, payloadID: tc.payloadRows} {
				if got := scalar(t, f, "SELECT count(*) FROM error_events WHERE id=?", id); got != want {
					t.Errorf("found %d rows for ID %s, want %d", got, id, want)
				}
			}
		})
	}
}

func TestS4_ING_10_S4_ING_11_S4_ISS_2_DedupeTransaction(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	const event = `{"event_id":"0000000000000000000000000000000a","message":"Example"}`
	out := f.req("POST", validPath, strings.NewReader("{}\n"+item("event", event, true)+item("event", "[]", true)), nil)
	if out.Code != 200 || !strings.Contains(out.Body.String(), "0000000000000000000000000000000a") {
		t.Fatalf("envelope was not committed: %d", out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM error_events") != 1 || scalar(t, f, "SELECT dropped_invalid FROM error_projects WHERE id='home'") != 1 {
		t.Fatal("event and parser drop were not committed together")
	}
	for i := range 2 {
		if i == 1 {
			f.exec(t, `DELETE FROM error_event_ids WHERE project_id='home'`)
		}
		if out := sendEvent(f, 1, 10, `,"message":"Example"`); out.Code != 200 {
			t.Fatalf("duplicate response %d", out.Code)
		}
		if scalar(t, f, "SELECT event_count FROM error_issues WHERE project_id='home'") != 1 {
			t.Fatal("duplicate changed aggregates")
		}
	}
	if out := sendEvent(f, 2, 10, `,"message":"Example"`); out.Code != 200 {
		t.Fatalf("same id in different project: %d", out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM error_events") != 2 {
		t.Fatal("project boundaries were lost")
	}
	if err := f.db.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE error_projects SET rate_limit_per_min=1 WHERE id='home'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if out := f.req("POST", validPath, strings.NewReader("{}\n"+item("event", "[]", false)), nil); out.Code != 200 {
		t.Fatal("could not spend initial token")
	}
	out = f.req("POST", validPath, strings.NewReader("{}\n"+
		item("event", `{"event_id":"0000000000000000000000000000000b","message":"Example"}`, false)+
		item("event", `{"event_id":"0000000000000000000000000000000c","message":"Example"}`, false)), nil)
	if out.Code != 200 || scalar(t, f, "SELECT event_count FROM error_issues WHERE project_id='home'") != 2 ||
		scalar(t, f, "SELECT dropped_rate FROM error_projects WHERE id='home'") != 1 {
		t.Fatal("extra event without a token was not dropped independently of the stored event")
	}
}

func TestS4_ISS_1_S4_ISS_7_RecheckBeforeCommit(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	ctx := t.Context()
	s := f.service
	scope := projectScope{"home", "home"}
	readAuth := func() authenticatedProject {
		t.Helper()
		p, err := readProject(ctx, f.db.Reader(), scope)
		if err != nil {
			t.Fatal(err)
		}
		return authenticatedProject{p, f.clock.Now()}
	}
	f.exec(t, "UPDATE error_projects SET keep_email=1, keep_extra=1 WHERE id='home'")
	auth := readAuth()
	body := []byte(`{"event_id":"00000000000000000000000000000100","message":"Test privacy","user":{"email":"fixture@example.test"},"extra":{"note":"private"}}`)
	e, err := s.prepare(body, "", auth, netip.Addr{})
	if err != nil || e.event.User.Email == "" || e.event.Extra == nil {
		t.Fatalf("event was not prepared under the original policy: %v", err)
	}
	f.exec(t, "UPDATE error_projects SET keep_email=0, keep_extra=0 WHERE id='home'")
	issue, err := s.commit(ctx, auth, []preparedEvent{e}, dropCounts{})
	if err != nil {
		t.Fatal(err)
	}
	row, err := readEvent(ctx, f.db.Reader(), scope, issue, e.event.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := decodeStored(row.data)
	if err != nil || bytes.Contains(data, []byte("fixture@example.test")) || bytes.Contains(data, []byte("private")) {
		t.Fatalf("updated project privacy did not govern the commit: %v", err)
	}
	for _, tc := range []struct {
		write, undo string
		status      int
	}{
		{"UPDATE error_projects SET public_key='00000000000000000000000000000111' WHERE id='home'", "UPDATE error_projects SET public_key='" + testKey + "' WHERE id='home'", 403},
		{"UPDATE error_projects SET paused=1 WHERE id='home'", "UPDATE error_projects SET paused=0 WHERE id='home'", 429},
		{"UPDATE workspaces SET status='suspended' WHERE id='home'", "UPDATE workspaces SET status='active' WHERE id='home'", 403},
		{"UPDATE error_projects SET deleted_ms=1 WHERE id='home'", "UPDATE error_projects SET deleted_ms=NULL WHERE id='home'", 403},
	} {
		auth = readAuth()
		f.exec(t, tc.write)
		_, err := s.commit(ctx, auth, []preparedEvent{e}, dropCounts{invalid: 1})
		if status := ingestErrorStatus(err); status != tc.status {
			t.Errorf("project recheck status=%d, want %d", status, tc.status)
		}
		f.exec(t, tc.undo)
	}
	if scalar(t, f, "SELECT dropped_invalid FROM error_projects WHERE id='home'") != 0 {
		t.Fatal("refused envelope wrote drop counters")
	}
}

func TestS4_ISS_3_S4_STO_7_IssueLimit(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	for i := 1; i <= 12; i++ {
		if out := sendEvent(f, 1, i, fmt.Sprintf(`,"fingerprint":["f%d"]`, i)); out.Code != 200 {
			t.Fatalf("event %d returned %d", i, out.Code)
		}
	}
	f.exec(t, "UPDATE error_projects SET max_issues=10 WHERE id='home'")
	if out := sendEvent(f, 1, 13, `,"fingerprint":["new"]`); out.Code != 200 {
		t.Fatalf("event at cap returned %d", out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM error_issues WHERE project_id='home'") != 13 ||
		scalar(t, f, "SELECT event_count FROM error_issues WHERE title='Too many issues'") != 1 {
		t.Fatal("lowered cap removed existing issues or skipped the fallback")
	}
	// Use the empty issues of a separate fixture to exercise freeing space without affecting stored byte accounting.
	f.exec(t, "DELETE FROM error_issues WHERE id IN (SELECT id FROM error_issues WHERE fingerprint<>'"+fallbackFingerprint+"' ORDER BY id LIMIT 3)")
	if got := sendEvent(f, 1, 14, `,"fingerprint":["new"]`); got.Code != 200 {
		t.Fatalf("event after delete returned %d", got.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM error_issues WHERE project_id='home' AND fingerprint<>?", fallbackFingerprint) != 10 {
		t.Fatal("fallback consumed an ordinary issue slot")
	}
}

func TestS4_ISS_4_S4_ISS_5_S4_ISS_6_Lifecycle(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	if out := sendEvent(f, 1, 1, `,"fingerprint":["issue"],"release":"r1","level":"debug"`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	now := f.clock.Now().UnixMilli()
	f.exec(t, fmt.Sprintf("UPDATE error_issues SET status='resolved', resolved_ms=%d, resolved_in_release='r1'", now))
	for i, props := range []string{`,"release":"r1"`, "", fmt.Sprintf(`,"release":"r2","timestamp":%d`, f.clock.Now().Add(-2*time.Hour).Unix())} {
		if out := sendEvent(f, 1, 2+i, `,"fingerprint":["issue"]`+props); out.Code != 200 {
			t.Fatal(out.Code)
		}
	}
	if scalar(t, f, "SELECT count(*) FROM error_issues WHERE status='resolved' AND regression_count=0") != 1 {
		t.Fatal("late, same-release, or release-less event regressed the issue")
	}
	if out := sendEvent(f, 1, 5, `,"fingerprint":["issue"],"release":"r2","level":"fatal"`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, fmt.Sprintf("UPDATE error_issues SET status='resolved', resolved_ms=%d", now))
	if out := sendEvent(f, 1, 6, `,"fingerprint":["issue"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, "UPDATE error_issues SET status='ignored', ignore_until_count=event_count+2")
	if out := sendEvent(f, 1, 7, `,"fingerprint":["issue"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM error_issues WHERE status='ignored'") != 1 {
		t.Fatal("count threshold ignored too soon")
	}
	if out := sendEvent(f, 1, 8, `,"fingerprint":["issue"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, fmt.Sprintf("UPDATE error_issues SET status='ignored', ignored_until_ms=%d", now+1000))
	f.clock.Advance(time.Second)
	if out := sendEvent(f, 1, 9, `,"fingerprint":["issue"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, `SELECT count(*) FROM error_issues WHERE status='unresolved' AND event_count=9 AND
		level='fatal' AND first_release='r1' AND last_release='r2' AND regression_count=2 AND ignored_until_ms IS NULL`) != 1 {
		t.Fatal("lifecycle or aggregates incorrect")
	}
}

func TestS4_ISS_6_UserAndEnvironmentCaps(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	if out := sendEvent(f, 1, 1, `,"fingerprint":["caps"],"environment":"env-0"`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, `WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<999)
		INSERT INTO error_user_hashes SELECT i.id, CAST(printf('%016d', n) AS BLOB) FROM error_issues i, seed`)
	f.exec(t, "UPDATE error_issues SET user_count=999")
	for i := 1; i <= 12; i++ {
		props := fmt.Sprintf(`,"fingerprint":["caps"],"environment":"env-%d","user":{"id":"user-%d"}`, i, i)
		if out := sendEvent(f, 1, i+1, props); out.Code != 200 {
			t.Fatalf("event %d returned %d", i, out.Code)
		}
	}
	if scalar(t, f, "SELECT count(*) FROM error_user_hashes") != 1000 ||
		scalar(t, f, `SELECT count(*) FROM error_issues WHERE user_count=1000 AND json_array_length(environments)=10 AND last_env='env-12'`) != 1 {
		t.Fatal("aggregate cap or last environment did not hold")
	}
}

func TestS4_STO_1_S4_STO_2_S4_STO_3_S4_STO_4_S4_STO_5_S4_3_FloodTrimAndBudgets(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	for i := 1; i <= 101; i++ {
		if out := sendEvent(f, 1, i, `,"fingerprint":["flood"]`); out.Code != 200 {
			t.Fatalf("event %d returned %d", i, out.Code)
		}
	}
	if scalar(t, f, "SELECT count(*) FROM error_events") != 50 || scalar(t, f, "SELECT event_count FROM error_issues") != 101 ||
		scalar(t, f, "SELECT dropped_flood FROM error_projects WHERE id='home'") != 1 ||
		scalar(t, f, "SELECT stored_bytes=(SELECT sum(size) FROM error_events) FROM error_projects WHERE id='home'") != 1 {
		t.Fatal("flood or trim broke event count, byte accounting, or the storage limit")
	}
	f.clock.Advance(time.Hour)
	p := scalar(t, f, "SELECT stored_bytes FROM error_projects WHERE id='home'")
	f.exec(t, "UPDATE error_projects SET stored_bytes=11*1024*1024, storage_budget_mb=10 WHERE id='home'")
	if out := sendEvent(f, 1, 102, `,"fingerprint":["flood"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, fmt.Sprintf("UPDATE error_projects SET stored_bytes=%d WHERE id='home'", p))
	f.exec(t, "UPDATE error_projects SET stored_bytes=1024*1024*1024 WHERE id='separate'")
	if out := sendEvent(f, 1, 103, `,"fingerprint":["flood"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, "SELECT dropped_budget FROM error_projects WHERE id='home'") != 2 ||
		scalar(t, f, "SELECT count(*) FROM error_events WHERE id IN (printf('%032x',102),printf('%032x',103))") != 0 {
		t.Fatal("budget dropped event was stored")
	}
	f.exec(t, "UPDATE error_projects SET stored_bytes=0 WHERE id='separate'")
	if out := sendEvent(f, 1, 104, `,"fingerprint":["flood"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM error_events WHERE id=printf('%032x',104)") != 1 {
		t.Fatal("storage remained blocked after usage dropped")
	}
}

func TestS4_ING_11_WriterBackpressure(t *testing.T) {
	t.Run("disk", func(t *testing.T) {
		f := ingestFixtureOptions(t, func(o *db.Options) { o.MinFreeBytes = math.MaxUint64 })
		if f.db.CheckDisk(t.Context()) == nil {
			t.Fatal("fixture did not trip the disk guard")
		}
		if out := sendEvent(f, 1, 1, ""); out.Code != 429 || out.Header().Get("Retry-After") != "60" {
			t.Fatalf("disk low = %d %q", out.Code, out.Header().Get("Retry-After"))
		}
	})
	t.Run("queue", func(t *testing.T) {
		f := ingestFixtureOptions(t, func(o *db.Options) { o.QueueLow = 1 })
		entered, release := make(chan struct{}), make(chan struct{})
		go func() {
			_ = f.db.Write(t.Context(), func(*db.Tx) error { close(entered); <-release; return errors.New("release test writer") })
		}()
		defer close(release)
		<-entered
		waiting := make(chan *httptest.ResponseRecorder, 1)
		go func() { waiting <- sendEvent(f, 1, 1, "") }()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		for f.db.Stats().QueueLow != 1 {
			if ctx.Err() != nil {
				t.Fatal("event did not reach the writer queue")
			}
			runtime.Gosched()
		}
		if out := sendEvent(f, 2, 1, ""); out.Code != 429 || out.Header().Get("Retry-After") != "5" {
			t.Fatalf("busy writer = %d %q", out.Code, out.Header().Get("Retry-After"))
		}
		f.clock.Advance(15 * time.Second)
		if out := <-waiting; out.Code != 429 || out.Header().Get("Retry-After") != "5" {
			t.Fatalf("queue timeout = %d %q", out.Code, out.Header().Get("Retry-After"))
		}
	})
}
