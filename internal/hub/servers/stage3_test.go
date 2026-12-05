package servers_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

type stage3Fields struct {
	a         *app.App
	tokenHook func(context.Context, *db.Tx, string) error
}

func (*stage3Fields) Name() string                { return "stage3_fields_fixture" }
func (*stage3Fields) Start(context.Context) error { return nil }
func (*stage3Fields) Stop(context.Context) error  { return nil }

func (f *stage3Fields) Register(a *app.App, _ *httpx.Router) error {
	f.a = a
	if f.tokenHook != nil {
		if err := a.Servers.RegisterTokenHook(f.tokenHook); err != nil {
			return err
		}
	}
	if err := a.DB.Write(context.Background(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `ALTER TABLE servers ADD COLUMN feature_note TEXT NOT NULL DEFAULT '';
			ALTER TABLE servers ADD COLUMN feature_label TEXT NOT NULL DEFAULT ''`)
		return err
	}); err != nil {
		return err
	}
	return a.Servers.RegisterFields(servers.FieldSet{
		Name: "fixture", Columns: []string{"feature_note", "feature_label"}, Writable: []string{"feature_note", "feature_label"},
		Validate: func(column string, raw json.RawMessage) (any, error) {
			var value string
			switch {
			case json.Unmarshal(raw, &value) != nil:
				return nil, errors.New("unexpected type")
			case value == "":
				return nil, &httpx.Error{
					Status: 400, Code: "validation", Message: "invalid fields",
					Fields: httpx.FieldErrors{column: {Code: "nonempty", Message: column + " is empty"}},
				}
			}
			return value, nil
		},
		Derived: func(fields map[string]any) map[string]any {
			return map[string]any{"feature_note_length": len(fields["feature_note"].(string))}
		},
	})
}

func stage3Server(t *testing.T, f *stage3Fields) (*apptest.Hub, apptest.Seed, string, servers.Enrollment) {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(f),
		apptest.WithEnv(map[string]string{"WATCHET_MACHINE_URL": "https://machine.test"}))
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug + "/servers"
	r := s.Dev.Do("POST", base, map[string]string{"name": "New server"})
	if r.Status() != 201 {
		t.Fatalf("create = %d %s", r.Status(), r.Code())
	}
	var item servers.Enrollment
	r.Decode(&item)
	return h, s, base, item
}

func TestS3_SRV_1_TokenHookRollback(t *testing.T) {
	stop := errors.New("hook failed")
	var wantID string
	var calls int
	f := &stage3Fields{tokenHook: func(ctx context.Context, tx *db.Tx, serverID string) error {
		calls++
		var cleared bool
		if err := tx.QueryRowContext(ctx, "SELECT token_hash IS NULL FROM servers WHERE id=?", serverID).Scan(&cleared); err != nil {
			return err
		}
		if !cleared || wantID != serverID {
			return errors.New("rotation columns were not visible to hook")
		}
		if calls == 1 {
			return stop
		}
		return nil
	}}
	h, s, _, issue := stage3Server(t, f)
	wantID = issue.Server.ID
	if _, err := f.a.Servers.Enroll(t.Context(), issue.Code, "host"); err != nil {
		t.Fatal(err)
	}
	rotate := func() error {
		return f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
			_, err := f.a.Servers.Rotate(tx.Context(), tx, s.W.ID, wantID, "fixture")
			return err
		})
	}
	if err := rotate(); !errors.Is(err, stop) {
		t.Fatalf("failed hook = %v", err)
	}
	if rows := h.Read(t, "SELECT token_hash IS NOT NULL AS enrolled FROM servers WHERE id=?", wantID); rows[0]["enrolled"] != int64(1) {
		t.Fatal("failed hook committed token rotation")
	}
	if err := rotate(); err != nil || calls != 2 {
		t.Fatalf("successful rotation = %v, calls %d", err, calls)
	}
	if err := f.a.Servers.RegisterTokenHook(f.tokenHook); err == nil {
		t.Fatal("registered a hook after freeze")
	}
}

func TestS3_SRV_2_S3_SRV_3_ServerFields(t *testing.T) {
	_, s, base, fixture := stage3Server(t, new(stage3Fields))
	path := base + "/" + fixture.Server.ID
	r := s.Dev.Do("PATCH", path, map[string]string{"feature_label": "", "feature_note": ""})
	if r.Status() != 400 || r.Code() != "validation" {
		t.Fatalf("validation = %d %s", r.Status(), r.Code())
	}
	var problem struct {
		Fields httpx.FieldErrors
	}
	r.Decode(&problem)
	for _, column := range []string{"feature_label", "feature_note"} {
		if got := problem.Fields[column]; got.Code != "nonempty" || got.Message != column+" is empty" {
			t.Errorf("%s details = %+v", column, got)
		}
	}
	bad := s.Dev.Do("PATCH", path, map[string]int{"feature_note": 2})
	if bad.Status() != 400 || bad.Code() != "bad_request" {
		t.Fatalf("wrong type = %d %s", bad.Status(), bad.Code())
	}
	r = s.Dev.Do("PATCH", path, map[string]string{"feature_note": "abc"})
	var patched map[string]any
	r.Decode(&patched)
	if r.Status() != 200 || patched["feature_note_length"] != float64(3) {
		t.Fatalf("patched response = %d %+v", r.Status(), patched)
	}
	var item map[string]any
	s.Dev.Do("GET", path, nil).Decode(&item)
	if item["feature_note_length"] != float64(3) {
		t.Fatalf("get response = %+v", item)
	}
	var list struct{ Items []map[string]any }
	s.Dev.Do("GET", base, nil).Decode(&list)
	if len(list.Items) != 1 || list.Items[0]["feature_note_length"] != float64(3) {
		t.Fatalf("list response = %+v", list)
	}
	var created struct{ Server map[string]any }
	s.Dev.Do("POST", base, map[string]string{"name": "Another server"}).Decode(&created)
	if created.Server["feature_note_length"] != float64(0) {
		t.Fatalf("create response = %+v", created.Server)
	}
}
