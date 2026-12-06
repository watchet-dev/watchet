package errtrack

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func TestS4_DB_2_ScopedStores(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(dir, "errors.db"), Clock: clock.NewFake(time.Unix(10, 0))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	ctx := t.Context()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	home := projectScope{workspace: "home", project: "project"}
	other := projectScope{workspace: "other", project: "project"}
	eventID := strings.Repeat("a", 32)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := workspaces.Create(ctx, tx, "home", "Home", "home"); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, "other", "Other", "other"); err != nil {
			return err
		}
		if err := insertProject(ctx, tx, home, 1, "Project", "other", eventID, "test-envelope"); err != nil {
			return err
		}
		if err := insertIssue(ctx, tx, home, issueRow{id: "issue", fingerprint: strings.Repeat("a", 64), title: "Issue", level: "error", platform: "other"}); err != nil {
			return err
		}
		if err := insertEvent(ctx, tx, home, "issue", eventRow{id: eventID, level: "error", data: []byte{1}}); err != nil {
			return err
		}
		if _, err := rememberEvent(ctx, tx, home, eventID, tx.Now().UnixMilli()); err != nil {
			return err
		}
		if _, err := incrementHour(ctx, tx, home, "issue", 0); err != nil {
			return err
		}
		_, err := insertUserHash(ctx, tx, home, "issue", [16]byte{1})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []projectScope{home, other, {workspace: "home", project: "missing"}} {
		want := error(nil)
		if scope != home {
			want = db.ErrNotFound
		}
		q := d.Reader()
		_, projectErr := readProject(ctx, q, scope)
		_, issueErr := readIssue(ctx, q, scope, "issue")
		_, eventErr := readEvent(ctx, q, scope, "issue", eventID)
		_, wrongIssue := readEvent(ctx, q, scope, "missing", eventID)
		for name, err := range map[string]error{"project": projectErr, "issue": issueErr, "event": eventErr} {
			if !errors.Is(err, want) {
				t.Errorf("%s in %+v = %v, want %v", name, scope, err, want)
			}
		}
		if !errors.Is(wrongIssue, db.ErrNotFound) {
			t.Errorf("wrong issue in %+v = %v", scope, wrongIssue)
		}
	}
}
