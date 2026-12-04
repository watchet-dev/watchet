package sites

import (
	"errors"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS2_ALR_2_S2_ALR_3_ScopedMuteData(t *testing.T) {
	t.Parallel()
	d := testDB(t)
	ctx := t.Context()
	first, second := int64(4500000), int64(4640000)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		s := testSite("first")
		s.MutedUntilMS = &first
		if err := insertSite(ctx, tx, "one", s); err != nil {
			return err
		}
		if err := insertSite(ctx, tx, "one", testSite("second")); err != nil {
			return err
		}
		if err := insertTarget(ctx, tx, "one", SSLTarget{ID: "ssl", Host: "example.test", Port: 443, Enabled: true, MutedUntilMS: &second}); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	q := d.Reader()
	check := func(id, source string, want *int64) {
		t.Helper()
		stamp, err := sourceMute(ctx, q, "one", id, source)
		if err != nil || stamp == nil && want != nil || stamp != nil && (want == nil || *stamp != *want) {
			t.Fatalf("mute for %s: %v (%v)", id, stamp, err)
		}
		if _, err := sourceMute(ctx, q, "two", id, source); !errors.Is(err, db.ErrNotFound) {
			t.Errorf("source visible across workspaces: %v", err)
		}
	}
	check("first", "site", &first)
	check("second", "site", nil)
	check("ssl", "ssl", &second)
	for _, id := range []string{"first", "second"} {
		if err := d.Write(ctx, func(tx *db.Tx) error { return insertLink(ctx, tx, "one", "ssl", id) }); err != nil {
			t.Fatal(err)
		}
		if id == "first" {
			check("ssl", "ssl", &first)
		}
	}
	check("ssl", "ssl", nil)
}
