package servers

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func TestS1_DB_8_S1_DB_11_ServerStore(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: clock.NewFake(time.Unix(100, 0))})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close(ctx)
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	code, hash := auth.NewToken("wte_")
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := workspaces.Create(ctx, tx, "one", "One", "one"); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, "two", "Two", "two"); err != nil {
			return err
		}
		return insertServer(ctx, tx, "one", "s", "Server", "[]", nil, hash, 200000)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := readServer(ctx, d.Reader(), "two", "s", nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
	if _, err := readMute(ctx, d.Reader(), "two", "s"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign mute: %v", err)
	}
	if found, err := serverExists(ctx, d.Reader(), "two", "s"); err != nil || found {
		t.Fatalf("foreign existence: %t, %v", found, err)
	}
	if ids, err := IDs(ctx, d.Reader(), "two"); err != nil || len(ids) != 0 {
		t.Fatalf("foreign IDs: %v, %v", ids, err)
	}
	if count, err := countServers(ctx, d.Reader(), "two"); err != nil || count != 0 {
		t.Fatalf("foreign count: %d, %v", count, err)
	}
	token, tokenHash := auth.NewToken("wta_")
	for _, write := range []struct {
		name string
		run  func(*db.Tx) error
	}{
		{"delete", func(tx *db.Tx) error { return deleteServer(ctx, tx, "two", "s") }},
		{"rotate", func(tx *db.Tx) error {
			_, err := rotateServer(ctx, tx, "two", "s", hash, 200000)
			return err
		}},
		{"consume", func(tx *db.Tx) error {
			_, err := consumeEnrollment(ctx, tx, "two", "s", hash, tokenHash, token[:12])
			return err
		}},
		{"patch", func(tx *db.Tx) error { return updateFields(ctx, tx, "two", "s", []string{"name"}, []any{"Changed"}) }},
	} {
		t.Run(write.name, func(t *testing.T) {
			if err := d.Write(ctx, write.run); !errors.Is(err, db.ErrNotFound) {
				t.Fatalf("foreign write: %v", err)
			}
		})
	}
	item, err := readServer(ctx, d.Reader(), "one", "s", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(item)
	if err != nil || strings.Contains(string(raw), code) || strings.Contains(string(raw), "hash") {
		t.Fatalf("secret in view: %s (%v)", raw, err)
	}
	var kind string
	var size int
	if err := d.Reader().QueryRowContext(ctx, "SELECT typeof(enroll_code_hash), length(enroll_code_hash) FROM servers WHERE id='s'").Scan(&kind, &size); err != nil || kind != "blob" || size != 32 {
		t.Fatalf("credential storage: %s %d %v", kind, size, err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := consumeEnrollment(ctx, tx, "one", "s", hash, tokenHash, token[:12])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader().QueryRowContext(ctx, "SELECT typeof(token_hash), length(token_hash) FROM servers WHERE id='s'").Scan(&kind, &size); err != nil || kind != "blob" || size != 32 {
		t.Fatalf("token storage: %s %d %v", kind, size, err)
	}
}
