package servers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/release"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type fixture struct {
	a      *app.App
	fields bool
	purge  []string
	fail   bool
}

func (*fixture) Name() string { return "servers_fixture" }
func (f *fixture) Register(a *app.App, _ *httpx.Router) error {
	f.a = a
	if err := a.Alerting.RegisterKind(alerting.KindSpec{Name: "test_down", SourceType: "server", Severity: alerting.Warning, DefaultOn: true}); err != nil {
		return err
	}
	if f.fields {
		if err := a.DB.Write(context.Background(), func(tx *db.Tx) error {
			_, err := tx.ExecContext(tx.Context(), "ALTER TABLE servers ADD COLUMN feature_note TEXT NOT NULL DEFAULT ''")
			return err
		}); err != nil {
			return err
		}
		if err := a.Servers.RegisterFields(servers.FieldSet{Name: "test", Columns: []string{"feature_note"}, Writable: []string{"feature_note"}, Validate: func(_ string, raw json.RawMessage) (any, error) {
			var val string
			err := json.Unmarshal(raw, &val)
			return val, err
		}}); err != nil {
			return err
		}
	}
	if err := a.Servers.RegisterPurge("first", func(context.Context, *db.Tx, string) error { f.purge = append(f.purge, "first"); return nil }); err != nil {
		return err
	}
	return a.Servers.RegisterPurge("second", func(context.Context, *db.Tx, string) error {
		f.purge = append(f.purge, "second")
		if f.fail {
			return errors.New("test purge failed")
		}
		return nil
	})
}
func (*fixture) Start(context.Context) error { return nil }
func (*fixture) Stop(context.Context) error  { return nil }

func newFixture(t *testing.T, fields bool) (*apptest.Hub, *fixture) {
	t.Helper()
	f := &fixture{fields: fields}
	h := apptest.New(t, apptest.WithModules(f), apptest.WithAgentRelease("1.2.3"),
		apptest.WithEnv(map[string]string{"WATCHET_MACHINE_URL": "https://machine.example"}))
	if err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		if err := workspaces.Create(tx.Context(), tx, "one", "One", "one"); err != nil {
			return err
		}
		return workspaces.Create(tx.Context(), tx, "two", "Two", "two")
	}); err != nil {
		t.Fatal(err)
	}
	return h, f
}

func (f *fixture) create(t *testing.T, ws string) servers.Enrollment {
	t.Helper()
	var result servers.Enrollment
	if err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		var err error
		result, err = f.a.Servers.Create(tx.Context(), tx, ws, "tester", "Server", nil, nil, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestS1_SRV_1_S1_SRV_2_S8_HUB_3_CreateAndQuota(t *testing.T) {
	h, f := newFixture(t, false)
	item := f.create(t, "one")
	if item.Server.Enrolled || !item.Server.EnrollPending || !strings.HasPrefix(item.Code, "wte_") ||
		item.InstallCmd != "curl -fsSL '"+release.Repository+"/releases/download/v1.2.3/install-agent.sh' | sudo sh -s -- --hub 'https://machine.example' --enroll "+item.Code {
		t.Fatal("invalid enrollment response")
	}
	rows := h.Read(t, "SELECT action,meta FROM audit_log WHERE action='server.create'")
	if len(rows) != 1 || strings.Contains(fmt.Sprint(rows), item.Code) {
		t.Fatal("invalid audit")
	}
	if err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		if _, err := tx.ExecContext(tx.Context(), "UPDATE workspaces SET limit_servers=1 WHERE id='one'"); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		_, err := f.a.Servers.Create(tx.Context(), tx, "one", "tester", "Second", nil, nil, nil)
		return err
	})
	var problem *httpx.Error
	if !errors.As(err, &problem) || problem.Code != "quota_exceeded" {
		t.Fatalf("quota: %v", err)
	}
}

func TestS8_HUB_3_NoReleaseNoCommand(t *testing.T) {
	_, f := newFixture(t, false)
	svc := servers.New(f.a.DB, f.a.Clock, f.a.Alerting, f.a.Quota, func() string { return "https://machine.example" }, "")
	if err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		issue, err := svc.Create(tx.Context(), tx, "one", "tester", "Server", nil, nil, nil)
		if issue.InstallCmd != "" || !strings.HasPrefix(issue.Code, "wte_") {
			t.Errorf("a build without a release: command %q, code %q", issue.InstallCmd, issue.Code)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS1_SRV_2_RejectUnsafeInstallerOrigin(t *testing.T) {
	_, f := newFixture(t, false)
	svc := servers.New(f.a.DB, f.a.Clock, f.a.Alerting, f.a.Quota, func() string {
		return "https://machine.example;echo"
	}, "1.2.3")
	err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
		issue, err := svc.Create(tx.Context(), tx, "one", "tester", "Server", nil, nil, nil)
		if issue.InstallCmd != "" {
			t.Error("invalid origin returned an installer command")
		}
		return err
	})
	if err == nil {
		t.Fatal("accepted a machine origin containing a shell metacharacter")
	}
}

func TestS1_SRV_3_ConcurrentAndExpiredEnrollment(t *testing.T) {
	h, f := newFixture(t, false)
	one, two := f.create(t, "one"), f.create(t, "two")
	ctx := t.Context()
	var winner atomic.Int32
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() {
			result, err := f.a.Servers.Enroll(ctx, one.Code, "test")
			if err == nil {
				winner.Add(1)
				if result.ServerID != one.Server.ID || result.ServerID == two.Server.ID || result.HubURL != "https://machine.example" {
					t.Error("wrong enrollment owner")
				}
			} else if !errors.Is(err, servers.ErrEnrollInvalid) {
				t.Errorf("invalid response: %v", err)
			}
		})
	}
	group.Wait()
	if winner.Load() != 1 {
		t.Fatalf("enrollment winners=%d", winner.Load())
	}
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error { return workspaces.SetStatus(tx.Context(), tx, "two", workspaces.Suspended) }); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.Servers.Enroll(ctx, two.Code, "test"); !errors.Is(err, servers.ErrEnrollInvalid) {
		t.Fatalf("suspended enrollment: %v", err)
	}
	expiring := f.create(t, "one")
	h.Clock().Advance(30 * time.Minute)
	if _, err := f.a.Servers.Enroll(ctx, expiring.Code, "test"); !errors.Is(err, servers.ErrEnrollInvalid) {
		t.Fatalf("expiry: %v", err)
	}
}

func TestS1_SRV_4_S1_SRV_7_RotateAndRestore(t *testing.T) {
	h, f := newFixture(t, false)
	one := f.create(t, "one")
	ctx := t.Context()
	if _, err := f.a.Servers.Enroll(ctx, one.Code, "old"); err != nil {
		t.Fatal(err)
	}
	var rotation servers.Enrollment
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error {
		var err error
		rotation, err = f.a.Servers.Rotate(tx.Context(), tx, "one", one.Server.ID, "tester")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := h.Read(t, "SELECT token_hash,token_gen FROM servers WHERE id=?", one.Server.ID); got[0]["token_hash"] != nil || got[0]["token_gen"] != int64(2) {
		t.Fatal("rotation did not invalidate token")
	}
	if _, err := f.a.Servers.Enroll(ctx, rotation.Code, "new"); err != nil {
		t.Fatal(err)
	}
	pending := f.create(t, "one")
	var report strings.Builder
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error { return servers.Restore(tx.Context(), tx, &report) }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "1 ") {
		t.Fatalf("restore report: %s", &report)
	}
	if _, err := f.a.Servers.Enroll(ctx, pending.Code, "restored"); !errors.Is(err, servers.ErrEnrollInvalid) {
		t.Fatalf("restored enrollment: %v", err)
	}
}

func TestS1_SRV_5_S1_SRV_6_S1_SRV_8_DeleteAndPurge(t *testing.T) {
	h, f := newFixture(t, false)
	ctx := t.Context()
	item := f.create(t, "one").Server
	other := f.create(t, "two").Server
	resolver, ok := f.a.Alerting.Source("server")
	if !ok {
		t.Fatal("server source not registered")
	}
	if ok, err := resolver.Exists(ctx, f.a.DB.Reader(), "two", item.ID); err != nil || ok {
		t.Fatalf("foreign source: %v %v", ok, err)
	}
	if ok, err := resolver.Exists(ctx, f.a.DB.Reader(), "one", item.ID); err != nil || !ok {
		t.Fatalf("source: %v %v", ok, err)
	}
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO agent_commands(id,server_id,name,state,timeout_s,created) VALUES ('01ARZ3NDEKTSV4RRFFQ69G5FAV',?,'agent.info','pending',30,1)", item.ID); err != nil {
			return err
		}
		return f.a.Alerting.Open(ctx, tx, alerting.Event{WorkspaceID: "one", SourceType: "server", SourceID: item.ID, Kind: "test_down", Severity: alerting.Warning, URL: "/w/one/servers"})
	}); err != nil {
		t.Fatal(err)
	}
	f.fail = true
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error { return f.a.Servers.Delete(tx.Context(), tx, "one", item.ID, "tester") }); err == nil {
		t.Fatal("delete should roll back")
	}
	if got := h.Read(t, "SELECT state FROM incidents WHERE source_id=?", item.ID); len(got) != 1 || got[0]["state"] != "open" {
		t.Fatal("incident changed on rollback")
	}
	f.fail = false
	f.purge = nil
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error { return f.a.Servers.Delete(tx.Context(), tx, "one", item.ID, "tester") }); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.purge, ","); got != "first,second" {
		t.Fatalf("purge order: %s", got)
	}
	if rows := h.Read(t, "SELECT id FROM agent_commands WHERE server_id=?", item.ID); len(rows) != 0 {
		t.Fatal("cascade missed")
	}
	if got := h.Read(t, "SELECT state,last_reason FROM incidents WHERE source_id=?", item.ID); got[0]["state"] != "resolved" || got[0]["last_reason"] != "server deleted" {
		t.Fatal("incident unresolved")
	}
	if err := f.a.Servers.PurgeWorkspace(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.Servers.Get(ctx, f.a.DB.Reader(), "two", other.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("server survived purge: %v", err)
	}
	if rows := h.Read(t, "SELECT id FROM audit_log WHERE action='server.delete'"); len(rows) != 1 {
		t.Fatal("unexpected delete audit")
	}
}

func TestS1_SRV_9_S1_SRV_10_Fields(t *testing.T) {
	_, f := newFixture(t, true)
	ctx := t.Context()
	if err := f.a.Servers.RegisterFields(servers.FieldSet{Name: "late", Columns: []string{"late_field"}}); err == nil {
		t.Fatal("accepted late field set")
	}
	item := f.create(t, "one").Server
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := f.a.Servers.Patch(tx.Context(), tx, "one", item.ID, "tester", map[string]json.RawMessage{"feature_note": json.RawMessage(`"saved"`), "tags": json.RawMessage(`["pi"]`)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := f.a.Servers.Get(ctx, f.a.DB.Reader(), "one", item.ID)
	if err != nil || got.Fields["feature_note"] != "saved" || len(got.Tags) != 1 {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if err := f.a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := f.a.Servers.Patch(tx.Context(), tx, "one", item.ID, "tester", map[string]json.RawMessage{"token_hash": json.RawMessage(`null`)})
		return err
	}); err == nil {
		t.Fatal("accepted immutable field")
	}
}
