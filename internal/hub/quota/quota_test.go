package quota_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
)

type quotaModule struct {
	service *quota.Service
	egress  *egress.Service
	db      *db.DB
	clock   clock.Clock
}

func (*quotaModule) Name() string                { return "quota-fixture" }
func (*quotaModule) Stop(context.Context) error  { return nil }
func (*quotaModule) Start(context.Context) error { return nil }

func (m *quotaModule) Register(a *app.App, r *httpx.Router) error {
	m.db, m.clock = a.DB, a.Clock
	m.egress, m.service = a.Egress, a.Quota
	r.Workspace("/api/watchet/w/{ws}").Handle("POST /quota-fixture", access.Developer, m.create)
	r.Handle("POST /api/watchet/quota-fixture/test", access.Session, func(w http.ResponseWriter, r *http.Request) error {
		user, _ := access.UserFrom(r.Context())
		if err := m.service.AllowAction(user.ID, "channels.test"); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	return nil
}

func (m *quotaModule) create(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	workspace, _, _ := access.WorkspaceFrom(ctx)
	err := m.db.Write(ctx, func(tx *db.Tx) error {
		var current int64
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM notification_channels WHERE workspace_id = ?", workspace.ID).Scan(&current); err != nil {
			return err
		}
		if err := m.service.Check(ctx, tx, workspace.ID, "channels", current); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO notification_channels
			(id, workspace_id, name, type, config, created, updated) VALUES (?, ?, 'test', 'telegram', '{}', 0, 0)`,
			db.NewID(m.clock), workspace.ID)
		return err
	})
	if err == nil {
		w.WriteHeader(http.StatusCreated)
	}
	return err
}

func TestS1_QTA_1_S1_QTA_2_S1_QTA_3_WorkspaceLimit(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(&quotaModule{}))
	actors := h.Seed()
	path := "/api/watchet/workspaces/" + actors.W.ID + "/limits"
	get := actors.Adm.Do(http.MethodGet, path, nil)
	var limits quota.Limits
	get.Decode(&limits)
	if get.Status() != http.StatusOK || limits.WorkspaceID != actors.W.ID || limits.Limits["channels"] != 10 || limits.AllowPrivateTargets {
		t.Fatalf("unexpected default limits: %+v", limits)
	}
	denied := actors.Dev.Do(http.MethodGet, path, nil)
	if denied.Status() != http.StatusForbidden {
		t.Fatalf("non-admin read returned %d", denied.Status())
	}
	create := func(want int, code string) {
		t.Helper()
		res := actors.Dev.Do(http.MethodPost, "/api/watchet/w/"+actors.W.Slug+"/quota-fixture", nil)
		if res.Status() != want || code != "" && res.Code() != code {
			t.Fatalf("create: got %d, want %d %s", res.Status(), want, code)
		}
	}
	for range 10 {
		create(http.StatusCreated, "")
	}
	create(http.StatusConflict, "quota_exceeded")
	patch := func(body any, want int, code string, confirm bool) {
		t.Helper()
		var opts []apptest.ReqOption
		if confirm {
			opts = append(opts, apptest.Confirm("workspace.limits", actors.W.ID))
		}
		res := actors.Adm.Do(http.MethodPatch, path, body, opts...)
		if res.Status() != want || code != "" && res.Code() != code {
			t.Fatalf("PATCH: got %d, want %d %s", res.Status(), want, code)
		}
	}
	limitsBody := func(name string, n int) any { return map[string]any{"limits": map[string]int{name: n}} }
	patch(limitsBody("channels", 11), http.StatusForbidden, "confirm_required", false)
	patch(limitsBody("unknown", 1), http.StatusBadRequest, "validation", true)
	patch(limitsBody("channels", 1001), http.StatusBadRequest, "validation", true)
	patch(limitsBody("channels", 11), http.StatusOK, "", true)
	create(http.StatusCreated, "")
	patch(limitsBody("channels", 0), http.StatusOK, "", true)
	create(http.StatusConflict, "quota_exceeded")
	rows := h.Read(t, "SELECT count(*) AS n FROM notification_channels WHERE workspace_id = ?", actors.W.ID)
	if rows[0]["n"] != int64(11) {
		t.Fatalf("changing limit modified existing channels: %+v", rows)
	}
	audit := h.Read(t, `SELECT json_extract(meta, '$.limits.channels.from') AS old,
		json_extract(meta, '$.limits.channels.to') AS new FROM audit_log
		WHERE workspace_id = ? AND action = 'workspace.limits' ORDER BY id`, actors.W.ID)
	if len(audit) != 2 || audit[0]["old"] != int64(10) || audit[0]["new"] != int64(11) ||
		audit[1]["old"] != int64(11) || audit[1]["new"] != int64(0) {
		t.Fatalf("unexpected quota audit: %+v", audit)
	}
}

func TestS1_QTA_1_S1_QTA_2_RegistryAndHubLimit(t *testing.T) {
	t.Parallel()
	s := quota.New(clock.NewFake(time.Unix(1, 0)), nil)
	if err := s.Register("sites", 20); err != nil {
		t.Fatalf("register custom quota: %v", err)
	}
	if err := s.Register("channels", 10); err == nil {
		t.Fatal("duplicate quota registration succeeded")
	}
	if err := s.Register("invalid, column", 20); err == nil {
		t.Fatal("invalid column was registered")
	}
	three := func(context.Context, db.Querier, string) (int64, error) { return 3, nil }
	if err := s.Count("sites", three); err != nil {
		t.Fatalf("register counter: %v", err)
	}
	if s.Count("sites", three) == nil || s.Count("unknown", three) == nil || s.Count("channels", nil) == nil {
		t.Fatal("a duplicate, unregistered or nil counter was accepted")
	}
	s.Freeze()
	if err := s.Register("servers", 10); err == nil {
		t.Fatal("quota registration succeeded after freeze")
	}
	if err := s.Count("channels", three); err == nil {
		t.Fatal("counter registration succeeded after freeze")
	}
	ctx := t.Context()
	if usage, err := s.Usage(ctx, nil, "w"); err != nil || len(usage) != 1 || usage["sites"] != 3 {
		t.Fatalf("usage = %v, %v", usage, err)
	}
	if err := s.Check(ctx, nil, "", "channels", 49); err != nil {
		t.Fatalf("49 hub channels should allow one more: %v", err)
	}
	err := s.Check(ctx, nil, "", "channels", 50)
	var apiErr *httpx.Error
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict || apiErr.Code != "quota_exceeded" ||
		apiErr.Message != "limit of 50 channels reached" {
		t.Fatalf("unexpected hub quota error: %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("unregistered quota did not panic")
		}
	}()
	_ = s.Check(ctx, nil, "", "unknown", 0)
}

func TestS1_QTA_4_ChannelTestActionLimit(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(&quotaModule{}))
	actors := h.Seed()
	path := "/api/watchet/quota-fixture/test"
	for range 10 {
		if res := actors.Dev.Do(http.MethodPost, path, nil); res.Status() != http.StatusNoContent {
			t.Fatalf("burst request failed: %d", res.Status())
		}
	}
	res := actors.Dev.Do(http.MethodPost, path, nil)
	if res.Status() != http.StatusTooManyRequests || res.Code() != "rate_limited" || res.Header("Retry-After") != "6" {
		t.Fatalf("unexpected rate limit response: %d %q", res.Status(), res.Header("Retry-After"))
	}
	if res := actors.Other.Do(http.MethodPost, path, nil); res.Status() != http.StatusNoContent {
		t.Fatal("another user shared the exhausted action allowance")
	}
	h.Clock().Advance(6 * time.Second)
	if res := actors.Dev.Do(http.MethodPost, path, nil); res.Status() != http.StatusNoContent {
		t.Fatal("action allowance did not refill")
	}
}

func TestS1_API_8_InvalidateAfterCommit(t *testing.T) {
	t.Parallel()
	m := &quotaModule{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(m))
	actors := h.Seed()
	ctx, id := t.Context(), actors.W.ID
	path := "/api/watchet/workspaces/" + id + "/limits"
	before, err := m.egress.Workspace(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// private dials a private address with the workspace's current client; only the guard's verdict matters.
	private := func() error {
		t.Helper()
		client, err := m.egress.Workspace(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		dial, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		defer cancel()
		req, err := http.NewRequestWithContext(dial, http.MethodGet, "http://10.0.0.5:9/", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err == nil {
			_ = res.Body.Close()
		}
		return err
	}
	if err := private(); !errors.Is(err, egress.ErrNotAllowed) {
		t.Fatalf("private target before the policy change: %v", err)
	}
	body := map[string]bool{"allow_private_targets": true}
	if res := actors.Adm.Do(http.MethodPatch, path, body); res.Status() != http.StatusForbidden {
		t.Fatalf("unconfirmed policy change returned %d", res.Status())
	}
	unchanged, err := m.egress.Workspace(ctx, id)
	if err != nil || unchanged != before {
		t.Fatalf("unconfirmed policy change invalidated the cache: %v", err)
	}
	for range 2 {
		res := actors.Adm.Do(http.MethodPatch, path, body, apptest.Confirm("workspace.limits", id))
		var limits quota.Limits
		res.Decode(&limits)
		if res.Status() != http.StatusOK || !limits.AllowPrivateTargets {
			t.Fatalf("policy update returned %d: %+v", res.Status(), limits)
		}
	}
	after, err := m.egress.Workspace(ctx, id)
	if err != nil || after == before {
		t.Fatalf("policy change did not invalidate cached client: %v", err)
	}
	if err := private(); errors.Is(err, egress.ErrNotAllowed) {
		t.Fatal("private target still refused after the confirmed policy change")
	}
	audit := h.Read(t, `SELECT json_extract(meta, '$.allow_private_targets.from') AS old,
		json_extract(meta, '$.allow_private_targets.to') AS new FROM audit_log
		WHERE workspace_id = ? AND target_id = ? AND action = 'workspace.limits' ORDER BY id`, id, id)
	if len(audit) != 2 || audit[0]["old"] != int64(0) || audit[0]["new"] != int64(1) || audit[1]["new"] != nil {
		t.Fatalf("unexpected policy audit: %+v", audit)
	}
}

func TestS14_HST_1_HubStorageOffForNewWorkspaces(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(&quotaModule{}))
	actors := h.Seed()
	created := actors.Adm.Do(http.MethodPost, "/api/watchet/workspaces", map[string]string{"name": "Fresh", "slug": "fresh"})
	var ws struct {
		ID string `json:"id"`
	}
	created.Decode(&ws)
	if created.Status() != http.StatusCreated || ws.ID == "" {
		t.Fatalf("workspace create returned %d", created.Status())
	}
	path := "/api/watchet/workspaces/" + ws.ID + "/limits"
	var limits quota.Limits
	actors.Adm.Do(http.MethodGet, path, nil).Decode(&limits)
	if limits.AllowHubStorage {
		t.Fatalf("a new workspace may keep dumps in hub storage: %+v", limits)
	}
	body := map[string]bool{"allow_hub_storage": true}
	if res := actors.Adm.Do(http.MethodPatch, path, body); res.Status() != http.StatusForbidden {
		t.Fatalf("unconfirmed hub storage change returned %d", res.Status())
	}
	res := actors.Adm.Do(http.MethodPatch, path, body, apptest.Confirm("workspace.limits", ws.ID))
	res.Decode(&limits)
	if res.Status() != http.StatusOK || !limits.AllowHubStorage || limits.AllowPrivateTargets {
		t.Fatalf("hub storage update returned %d: %+v", res.Status(), limits)
	}
	audit := h.Read(t, `SELECT json_extract(meta, '$.allow_hub_storage.from') AS old,
		json_extract(meta, '$.allow_hub_storage.to') AS new FROM audit_log
		WHERE target_id = ? AND action = 'workspace.limits'`, ws.ID)
	if len(audit) != 1 || audit[0]["old"] != int64(0) || audit[0]["new"] != int64(1) {
		t.Fatalf("unexpected hub storage audit: %+v", audit)
	}
}
