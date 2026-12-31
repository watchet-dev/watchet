package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func expect(t *testing.T, r *apptest.Response, status int, code string) *apptest.Response {
	t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		t.Fatalf("response %d %s, want %d %s", r.Status(), r.Body(), status, code)
	}
	return r
}

func TestS4_API_3_S4_API_4_S4_API_5_S4_API_6_S4_API_7_S4_API_13_Projects(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors/projects"
	var first, second struct {
		ID, Name, DSN string
		IntID         int64  `json:"int_id"`
		PublicKey     string `json:"public_key"`
	}
	expect(t, s.Dev.Do("POST", base, map[string]any{"name": " B ", "allowed_origins": []string{"HTTPS://Example.com:443"}}), 201, "").Decode(&first)
	expect(t, s.Dev.Do("POST", base, map[string]string{"name": "A"}), 201, "").Decode(&second)
	if first.Name != "B" || first.IntID >= second.IntID || len(first.PublicKey) != 32 {
		t.Fatalf("project %v %v", first, second)
	}
	list := expect(t, s.Obs.Do("GET", base+"?limit=1", nil), 200, "")
	if !list.Contains(second.ID) || list.Contains(first.ID) {
		t.Fatalf("project order %s", list.Body())
	}
	path := base + "/" + first.ID
	if !expect(t, s.Obs.Do("GET", path, nil), 200, "").Contains(`"usage":{"events":0,"issues":0,"unresolved":0,"hub_full":false}`) {
		t.Fatal("missing usage")
	}
	expect(t, s.Dev.Do("PATCH", path, map[string]any{"keep_email": true, "rate_limit_per_min": 20}), 200, "")
	var rotated struct {
		PublicKey string `json:"public_key"`
	}
	expect(t, s.Dev.Do("POST", path+"/rotate-key", nil, apptest.Confirm("errors.rotate_key", first.ID)), 200, "").Decode(&rotated)
	if rotated.PublicKey == first.PublicKey || len(rotated.PublicKey) != 32 {
		t.Fatal("key was not rotated")
	}
	store := fmt.Sprintf("/api/%d/store/?sentry_key=", first.IntID)
	expect(t, h.Anon().Do("POST", store+first.PublicKey, map[string]string{"message": "old"}), 403, "forbidden")
	expect(t, h.Anon().Do("POST", store+rotated.PublicKey, map[string]string{"message": "canary-event-content"},
		apptest.Header("Origin", "https://example.com")), 200, "")
	for range 3 {
		expect(t, s.Dev.Do("POST", base, map[string]string{"name": "quota"}), 201, "")
	}
	expect(t, s.Dev.Do("POST", base, map[string]string{"name": "overflow"}), 409, "quota_exceeded")
	expect(t, s.Dev.Do("DELETE", path, nil, apptest.Confirm("errors.delete", first.ID)), 204, "")
	expect(t, s.Obs.Do("GET", path, nil), 404, "not_found")
	h.RestartFromWAL()
	var replacement struct {
		IntID int64 `json:"int_id"`
	}
	expect(t, s.Dev.Do("POST", base, map[string]string{"name": "replacement"}), 201, "").Decode(&replacement)
	if replacement.IntID <= second.IntID+3 {
		t.Fatalf("reused int id %d", replacement.IntID)
	}
	audit, err := json.Marshal(h.Read(t, "SELECT action,meta FROM audit_log WHERE action LIKE 'error_%' ORDER BY id"))
	if err != nil || strings.Contains(string(audit), first.PublicKey) || strings.Contains(string(audit), rotated.PublicKey) ||
		strings.Contains(string(audit), "canary-event-content") || !strings.Contains(string(audit), "keep_email") ||
		!strings.Contains(string(audit), "false") || !strings.Contains(string(audit), "true") {
		t.Fatalf("audit %s: %v", audit, err)
	}
}

func TestS4_VAL_1_S4_VAL_2_S4_VAL_3_S4_VAL_4_S4_VAL_5_Validation(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors"
	invalidProjects := []map[string]any{
		{"name": ""},
		{"platform": "unknown"},
		{"ip_mode": "hash"},
		{"min_alert_level": "trace"},
		{"rate_limit_per_min": 601},
		{"retention_d": 91},
		{"storage_budget_mb": 9},
		{"max_issues": 10001},
		{"muted_until_ms": -1},
		{"allowed_origins": []string{"HTTPS://Example.com:443", "https://example.com"}},
		{"allowed_origins": []string{"https://example.com/"}},
		{"alert_envs": []string{"same", "same"}},
		{"alert_envs": []string{"\n"}},
		{"alert_envs": []string{strings.Repeat("あ", 22)}},
	}
	var project struct{ ID string }
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "Valid"}), 201, "").Decode(&project)
	path := base + "/projects/" + project.ID
	for _, body := range invalidProjects {
		expect(t, s.Dev.Do("PATCH", path, body), 400, "validation")
	}
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]any{}), 400, "validation")
	expect(t, s.Dev.Do("PATCH", path, map[string]any{"public_key": "secret"}), 400, "bad_request")
	for field, wrongType := range map[string]any{"paused": "true", "muted_until_ms": "never"} {
		response := expect(t, s.Dev.Do("PATCH", path, map[string]any{field: wrongType}), 400, "validation")
		var body struct{ Fields map[string]json.RawMessage }
		response.Decode(&body)
		if _, ok := body.Fields[field]; !ok {
			t.Errorf("wrong type response omitted field %q: %s", field, response.Body())
		}
	}
	expect(t, s.Dev.Do("PATCH", path, map[string]any{"muted_until_ms": nil}), 200, "")
	var event struct {
		IssueID string `json:"issue_id"`
	}
	expect(t, s.Dev.Do("POST", path+"/test-event", nil), 200, "").Decode(&event)
	issue := base + "/issues/" + event.IssueID
	for _, body := range []map[string]any{
		{},
		{"status": "finished"},
		{"status": "resolved", "in_next_release": true},
		{"status": "unresolved", "in_next_release": false},
		{"status": "ignored", "ignore_for_s": 59},
		{"status": "ignored", "ignore_count": 1000001},
		{"status": "resolved", "ignore_count": 1},
	} {
		expect(t, s.Dev.Do("PATCH", issue, body), 400, "validation")
	}
	for _, body := range []map[string]any{
		{"ids": []string{}, "action": "resolve"},
		{"ids": []string{event.IssueID, event.IssueID}, "action": "ignore"},
		{"ids": []string{event.IssueID}, "action": "archive"},
	} {
		expect(t, s.Dev.Do("POST", base+"/issues/bulk", body), 400, "validation")
	}
}

func TestS4_VAL_2_RawOriginLength(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors/projects"
	var project struct{ ID string }
	expect(t, s.Dev.Do("POST", base, map[string]string{"name": "Origins"}), 201, "").Decode(&project)
	path := base + "/" + project.ID
	for _, size := range []int{255, 256} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			prefix := "https://" + strings.Repeat(strings.Repeat("a", 63)+".", 3)
			origin := prefix + strings.Repeat("d", size-len(prefix)-len(":443")) + ":443"
			body := map[string][]string{"allowed_origins": {origin}}
			if size == 255 {
				expect(t, s.Dev.Do("PATCH", path, body), 200, "")
				return
			}
			expect(t, s.Dev.Do("PATCH", path, body), 400, "validation")
		})
	}
}

func TestS4_API_8_S4_API_9_S4_API_10_S4_API_11_S4_API_12_S4_TST_1_S4_DSH_1_IssueViews(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors"
	var project struct {
		ID        string
		IntID     int64  `json:"int_id"`
		PublicKey string `json:"public_key"`
	}
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "App"}), 201, "").Decode(&project)
	projectPath := base + "/projects/" + project.ID
	var first, second struct {
		EventID string `json:"event_id"`
		IssueID string `json:"issue_id"`
	}
	expect(t, s.Dev.Do("POST", projectPath+"/test-event", nil), 200, "").Decode(&first)
	issue := base + "/issues/" + first.IssueID
	expect(t, s.Dev.Do("PATCH", issue, map[string]any{"status": "resolved"}), 200, "")
	h.Clock().Advance(time.Hour)
	expect(t, s.Dev.Do("POST", projectPath+"/test-event", nil), 200, "").Decode(&second)
	if second.IssueID != first.IssueID || second.EventID == first.EventID {
		t.Fatal("regression did not reuse issue")
	}
	if !expect(t, s.Obs.Do("GET", issue, nil), 200, "").Contains(`"regression_count":1`) {
		t.Fatal("missing regression")
	}
	incidents := h.Read(t, "SELECT kind FROM incidents WHERE source_id=? ORDER BY id", project.ID)
	if len(incidents) != 2 || incidents[0]["kind"] != "error_new_issue" || incidents[1]["kind"] != "error_regression" {
		t.Fatalf("test-event alerts %v", incidents)
	}
	if !expect(t, s.Obs.Do("GET", issue+"/histogram?hours=2", nil), 200, "").Contains(`"n":[1,1]`) {
		t.Fatal("hour boundary")
	}
	if !expect(t, s.Obs.Do("GET", issue+"/events?limit=1", nil), 200, "").Contains(second.EventID) {
		t.Fatal("event order")
	}
	eventRead := expect(t, s.Obs.Do("GET", issue+"/events/"+first.EventID, nil), 200, "")
	if !eventRead.Contains(first.IssueID) || !eventRead.Contains("WatchetTestEvent") {
		t.Fatal("event projection")
	}
	store := fmt.Sprintf("/api/%d/store/?sentry_key=%s", project.IntID, project.PublicKey)
	expect(t, h.Anon().Do("POST", store, map[string]string{"message": "before %_ after", "level": "warning", "environment": "stage"}), 200, "")
	filter := base + "/issues?level=warning&environment=stage&project=" + project.ID + "&q=" + url.QueryEscape("%_")
	list := expect(t, s.Obs.Do("GET", filter, nil), 200, "")
	if !list.Contains("before %_ after") || list.Contains(first.IssueID) {
		t.Fatalf("filter %s", list.Body())
	}
	var filtered struct{ Items []struct{ ID string } }
	list.Decode(&filtered)
	expect(t, s.Obs.Do("GET", base+"/issues/"+filtered.Items[0].ID+"/events/"+first.EventID, nil), 404, "not_found")
	var otherProject struct {
		ID        string
		IntID     int64  `json:"int_id"`
		PublicKey string `json:"public_key"`
	}
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "Another app"}), 201, "").Decode(&otherProject)
	otherStore := fmt.Sprintf("/api/%d/store/?sentry_key=%s", otherProject.IntID, otherProject.PublicKey)
	expect(t, h.Anon().Do("POST", otherStore, map[string]string{"message": "other project", "event_id": first.EventID}), 200, "")
	var otherList struct{ Items []struct{ ID string } }
	expect(t, s.Obs.Do("GET", base+"/issues?project="+otherProject.ID, nil), 200, "").Decode(&otherList)
	if len(otherList.Items) != 1 || !expect(t, s.Obs.Do("GET", base+"/issues/"+otherList.Items[0].ID+"/events/"+first.EventID, nil), 200, "").Contains("other project") {
		t.Fatal("event did not stay in its project")
	}
	expect(t, s.Obs.Do("GET", base+"/issues?status=missing", nil), 400, "bad_request")
	other := "/api/watchet/w/" + s.W2.Slug + "/errors/issues"
	expect(t, s.Other.Do("GET", other+"/"+first.IssueID, nil), 404, "not_found")
	expect(t, s.Other.Do("GET", other+"?project="+project.ID, nil), 404, "not_found")
	bulk := base + "/issues/bulk"
	expect(t, s.Dev.Do("POST", bulk, map[string]any{"ids": []string{first.IssueID, "unknown"}, "action": "ignore"}), 404, "not_found")
	if !expect(t, s.Obs.Do("GET", issue, nil), 200, "").Contains(`"status":"unresolved"`) {
		t.Fatal("bulk failed to roll back")
	}
	dashboard := expect(t, s.Obs.Do("GET", "/api/watchet/w/"+s.W.Slug+"/dashboard/summary", nil), 200, "")
	var summary struct {
		Errors struct {
			Unresolved int `json:"unresolved"`
			New        int `json:"new_24h"`
			Latest     []struct {
				IssueID  string `json:"issue_id"`
				Project  string `json:"project"`
				LastSeen int64  `json:"last_seen_ms"`
			} `json:"latest"`
		} `json:"errors"`
	}
	dashboard.Decode(&summary)
	latest := summary.Errors.Latest
	if summary.Errors.Unresolved != 3 || summary.Errors.New != 3 || len(latest) != 3 || latest[0].LastSeen == 0 {
		t.Fatalf("dashboard %s", dashboard.Body())
	}
	for i := 1; i < len(latest); i++ {
		if latest[i].LastSeen > latest[i-1].LastSeen || latest[i].IssueID == "" || latest[i].Project == "" {
			t.Fatalf("dashboard latest order %s", dashboard.Body())
		}
	}
	expect(t, s.Dev.Do("PATCH", projectPath, map[string]bool{"paused": true}), 200, "")
	expect(t, s.Dev.Do("POST", projectPath+"/test-event", nil), 409, "invalid_state")
}

func TestS4_API_12_S4_VAL_5_BulkDelete(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors"
	var project struct {
		ID        string
		IntID     int64  `json:"int_id"`
		PublicKey string `json:"public_key"`
	}
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "App"}), 201, "").Decode(&project)
	store := fmt.Sprintf("/api/%d/store/?sentry_key=%s", project.IntID, project.PublicKey)
	for i := range 4 {
		expect(t, h.Anon().Do("POST", store, map[string]any{"message": "noise", "fingerprint": []string{fmt.Sprint(i)}}), 200, "")
	}
	var list struct{ Items []struct{ ID string } }
	expect(t, s.Obs.Do("GET", base+"/issues", nil), 200, "").Decode(&list)
	if len(list.Items) != 4 {
		t.Fatalf("%d issues, want 4", len(list.Items))
	}
	ids := []string{list.Items[0].ID, list.Items[1].ID, list.Items[2].ID}
	bulk := base + "/issues/bulk"
	count := func(query string, args ...any) int { return len(h.Read(t, query, args...)) }

	expect(t, s.Obs.Do("POST", bulk, map[string]any{"ids": ids, "action": "delete"}), 403, "")
	expect(t, s.Dev.Do("POST", bulk, map[string]any{"ids": []string{ids[0], "unknown"}, "action": "delete"}), 404, "not_found")
	if n := count("SELECT id FROM error_issues WHERE project_id=?", project.ID); n != 4 {
		t.Fatalf("a refused bulk delete left %d of 4 issues", n)
	}
	if !expect(t, s.Dev.Do("POST", bulk, map[string]any{"ids": ids, "action": "delete"}), 200, "").Contains(`"updated":3`) {
		t.Fatal("the answer does not count the deleted issues")
	}
	if issues, events := count("SELECT id FROM error_issues WHERE project_id=?", project.ID),
		count("SELECT id FROM error_events WHERE project_id=?", project.ID); issues != 1 || events != 1 {
		t.Fatalf("%d issues and %d events are left, want one of each", issues, events)
	}
	if n := count(`SELECT 1 FROM error_projects p WHERE p.id=? AND p.stored_bytes=
		(SELECT sum(size) FROM error_events WHERE project_id=p.id)`, project.ID); n != 1 {
		t.Fatal("stored_bytes does not match the events that are left")
	}
	if n := count("SELECT id FROM audit_log WHERE action='error_issue.delete'"); n != 3 {
		t.Fatalf("%d audit rows for 3 deleted issues", n)
	}
	expect(t, s.Dev.Do("POST", bulk, map[string]any{"ids": ids, "action": "delete"}), 404, "not_found")
	if n := count("SELECT id FROM audit_log WHERE action='error_issue.delete'"); n != 3 {
		t.Fatalf("a repeated delete wrote audit rows: %d", n)
	}
}

func TestS4_API_2_S4_WIRE_1_DSN(t *testing.T) {
	pattern := regexp.MustCompile(`^https?://[\w]+@[\w.-]+(?::\d+)?/\d+$`)
	for _, tc := range []struct {
		origin string
		valid  bool
	}{
		{"https://errors.example", true},
		{"https://192.0.2.1:8443", true},
		{"https://[2001:db8::1]:8443", false},
		{"", false},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			h := apptest.New(t, apptest.WithAdmin(), apptest.WithEnv(map[string]string{"WATCHET_PUBLIC_URL": "", "WATCHET_MACHINE_URL": tc.origin}))
			s := h.Seed()
			path := "/api/watchet/w/" + s.W.Slug + "/errors/projects"
			var p struct{ DSN *string }
			expect(t, s.Dev.Do("POST", path, map[string]string{"name": "DSN test"}), 201, "").Decode(&p)
			if !tc.valid {
				if p.DSN != nil {
					t.Fatalf("expected null DSN, got %q", *p.DSN)
				}
				return
			}
			if p.DSN == nil || !pattern.MatchString(*p.DSN) {
				t.Fatalf("invalid DSN %v", p.DSN)
			}
			u, err := url.Parse(*p.DSN)
			if err != nil {
				t.Fatal(err)
			}
			endpoint := "/api" + u.Path + "/envelope/?sentry_key=" + u.User.Username()
			expect(t, h.Anon().Do("POST", endpoint, nil, func(_ *apptest.Client, r *http.Request) {
				r.Host = u.Host
				r.Header.Del("Origin")
				putBody(r, "{}\n{\"type\":\"event\"}\n{\"message\":\"DSN routing\"}")
			}), 200, "")
		})
	}
}

func TestS4_OBS_1_S4_6_Metrics(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors/projects"
	var project struct {
		ID        string
		IntID     int64  `json:"int_id"`
		PublicKey string `json:"public_key"`
	}
	expect(t, s.Dev.Do("POST", base, map[string]any{"name": "Metrics", "rate_limit_per_min": 1}), 201, "").Decode(&project)
	path := fmt.Sprintf("/api/%d/", project.IntID)
	key := "?sentry_key=" + project.PublicKey
	expect(t, h.Anon().Do("POST", path+"store/"+key, map[string]string{"message": "accepted"}), 200, "")
	expect(t, h.Anon().Do("POST", path+"envelope/"+key, nil, func(_ *apptest.Client, r *http.Request) {
		putBody(r, "{}\n{\"type\":\"attachment\"}\nexample")
	}), 200, "")
	expect(t, h.Anon().Do("POST", path+"store/"+key, map[string]string{"message": "accepted too"}), 200, "")
	expect(t, h.Anon().Do("POST", path+"store/"+key, map[string]string{"message": "limited"}), 429, "rate_limited")
	expect(t, h.Anon().Do("POST", path+"store/", nil), 401, "unauthenticated")
	for range 10 {
		expect(t, s.Dev.Do("POST", base+"/"+project.ID+"/test-event", nil), 200, "")
	}
	if expect(t, s.Dev.Do("POST", base+"/"+project.ID+"/test-event", nil), 429, "rate_limited").Header("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
	metrics := expect(t, s.Mach.Do("GET", "/api/watchet/self/metrics", nil), 200, "")
	for _, line := range []string{
		`watchet_ingest_events_total{status="accepted"} 2`, `watchet_ingest_events_total{status="dropped"} 1`,
		`watchet_ingest_events_total{status="rate_limited"} 1`, `watchet_ingest_events_total{status="rejected"} 1`,
		`watchet_ingest_requests_in_flight 0`, `watchet_error_stored_bytes `,
		`watchet_ratelimit_rejected_total{limiter="errors_project"} 1`,
		`watchet_ratelimit_rejected_total{limiter="errors_global"} 0`,
		`watchet_ratelimit_rejected_total{limiter="errors.test_event"} 1`,
	} {
		if !metrics.Contains(line) {
			t.Errorf("missing metric %s", line)
		}
	}
}

func putBody(r *http.Request, body string) {
	r.Body = io.NopCloser(strings.NewReader(body))
	r.ContentLength = int64(len(body))
}

func TestS4_NRM_1_S4_API_10_EventDetailKeepsLargeIntegers(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/errors"
	var project struct {
		ID        string
		IntID     int64  `json:"int_id"`
		PublicKey string `json:"public_key"`
	}
	expect(t, s.Dev.Do("POST", base+"/projects", map[string]string{"name": "App"}), 201, "").Decode(&project)
	expect(t, s.Dev.Do("PATCH", base+"/projects/"+project.ID, map[string]any{"keep_extra": true}), 200, "")
	big := json.Number("9007199254740993")
	event := "0123456789abcdef0123456789abcdef"
	store := fmt.Sprintf("/api/%d/store/?sentry_key=%s", project.IntID, project.PublicKey)
	expect(t, h.Anon().Do("POST", store, map[string]any{
		"event_id": event, "message": "big numbers", "extra": map[string]any{"order": big},
		"breadcrumbs": []map[string]any{{"message": "", "data": map[string]any{"order": big}}},
	}), 200, "")
	var list struct{ Items []struct{ ID string } }
	expect(t, s.Obs.Do("GET", base+"/issues?project="+project.ID, nil), 200, "").Decode(&list)
	detail := expect(t, s.Obs.Do("GET", base+"/issues/"+list.Items[0].ID+"/events/"+event, nil), 200, "")
	if n := strings.Count(string(detail.Body()), `"order":9007199254740993`); n != 2 {
		t.Fatalf("exact digits in %d of 2 places: %s", n, detail.Body())
	}
}
