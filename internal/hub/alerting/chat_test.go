package alerting

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type refusingMuter struct{ routeFixture }

func (*refusingMuter) Mute(context.Context, *db.Tx, string, string, time.Time, string) error {
	return &httpx.Error{Status: http.StatusConflict, Code: "not_allowed", Message: "an automatic target follows its sites"}
}

// TestS16_TG_4_RefusedMuteIsGone checks that a mute the object refuses answers the press as not working instead of
// failing it, so the press is confirmed and later updates do not wait behind it.
func TestS16_TG_4_RefusedMuteIsGone(t *testing.T) {
	t.Parallel()
	e, d, _ := fixture(t)
	ctx := t.Context()
	if err := e.RegisterSource("test", new(refusingMuter)); err != nil {
		t.Fatal(err)
	}
	if err := e.RegisterKind(KindSpec{Name: "test_down", SourceType: "test", Severity: Warning, DefaultOn: true}); err != nil {
		t.Fatal(err)
	}
	var result PressResult
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('one', 'One', 'one', 0, 0)`); err != nil {
			return err
		}
		if err := e.Open(ctx, tx, Event{WorkspaceID: "one", SourceType: "test", SourceID: "api", Kind: "test_down", Severity: Warning, URL: "/w/one/test"}); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM incidents").Scan(&id); err != nil {
			return err
		}
		scope := "one"
		var err error
		result, err = e.MuteFromChat(ctx, tx, &scope, id, tx.Now().Add(time.Hour), ChatUser{Name: "Ann", TelegramID: 1})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var audits int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE action = 'incident.mute'").Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if result.Outcome != PressGone || audits != 0 {
		t.Fatalf("result %+v, %d mute audits", result, audits)
	}
}
