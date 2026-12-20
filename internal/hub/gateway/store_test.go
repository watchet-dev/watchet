package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS1_GW_12_RevokeWhileHandshakeReaderIsBlocked(t *testing.T) {
	d := testDB(t)
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), "UPDATE servers SET token_hash=zeroblob(32), token_prefix='wta_12345678' WHERE id='server'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	reader := d.Reader().(*sql.DB)
	reader.SetMaxOpenConns(1)
	conn, err := reader.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	g := New(d, clock.Real(), slog.Default())
	s := &session{g: g, peer: Peer{ServerID: "server", WorkspaceID: "one"}, id: db.NewID(g.clock)}
	blocked := reader.Stats().WaitCount
	attached := make(chan error, 1)
	go func() {
		_, err := s.attach(t.Context(), proto.Hello{AgentVersion: "1.2.3", Capabilities: []string{}})
		attached <- err
	}()
	wall := clock.Real()
	deadline := wall.Now().Add(3 * time.Second)
	for reader.Stats().WaitCount == blocked {
		select {
		case err := <-attached:
			t.Fatalf("handshake finished before reaching the blocked reader: %v", err)
		default:
		}
		if wall.Now().After(deadline) {
			t.Fatal("handshake did not reach the blocked reader")
		}
		_ = wall.Sleep(t.Context(), time.Millisecond)
	}
	revoked := make(chan struct{})
	go func() {
		g.Revoke("other", RevokeToken)
		close(revoked)
	}()
	select {
	case <-revoked:
	case <-time.After(time.Second):
		t.Error("a blocked reader delayed revocation of another server")
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-attached; err != nil {
		t.Fatal(err)
	}
	<-revoked
}

func TestS1_DB_8_CommandStoreScope(t *testing.T) {
	d := testDB(t)
	ctx := t.Context()
	own := Peer{WorkspaceID: "one", ServerID: "server"}
	foreign := Peer{WorkspaceID: "two", ServerID: "server"}
	item := commandRow{ID: "01ARZ3NDEKTSV4RRFFQ69G5FAV", Name: "agent.info", Args: []byte("{}"), TimeoutS: 30}
	if err := d.Write(ctx, func(tx *db.Tx) error { return insertCommand(ctx, tx, foreign, item) }); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign insert: %v", err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error { return insertCommand(ctx, tx, own, item) }); err != nil {
		t.Fatal(err)
	}
	if _, err := getCommand(ctx, d.Reader(), foreign, item.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
	if got, err := deliverableCommands(ctx, d.Reader(), foreign, 0); err != nil || len(got) != 0 {
		t.Fatalf("foreign delivery: %v %v", got, err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error { return ackCommand(ctx, tx, foreign, item.ID, 1) }); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign ack: %v", err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		return finishCommand(ctx, tx, foreign, CommandResult{ID: item.ID, State: "done"})
	}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign result: %v", err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := recordProgress(ctx, tx, foreign, item.ID, 1); err != nil {
			return err
		}
		return failUnsent(ctx, tx, foreign, item.ID)
	}); err != nil {
		t.Fatal(err)
	}
	got, err := getCommand(ctx, d.Reader(), own, item.ID)
	if err != nil || got.State != "pending" || got.LastProgressMS != nil {
		t.Fatalf("changed owning command: %+v %v", got, err)
	}
	const sessionID = "01ARZ3NDEKTSV4RRFFQ69G5FAW"
	if _, _, err := peerStatus(ctx, d.Reader(), foreign); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign peer: %v", err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE servers SET token_hash=zeroblob(32), token_prefix='wta_12345678' WHERE id=?", own.ServerID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		return recordHello(ctx, tx, foreign, sessionID, "1.2.3", "{}", "[]")
	}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign hello: %v", err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := recordHello(ctx, tx, own, sessionID, "1.2.3", "{}", "[]"); err != nil {
			return err
		}
		if err := touchSession(ctx, tx, foreign, sessionID, 100001); err != nil {
			return err
		}
		if err := clearSession(ctx, tx, foreign, sessionID); err != nil {
			return err
		}
		sent, err := markSent(ctx, tx, foreign, sessionID, item.ID, 100000, false)
		if sent {
			t.Error("foreign peer marked command sent")
		}
		if err != nil {
			return err
		}
		_, err = markSent(ctx, tx, own, sessionID, item.ID, 100000, false)
		if err != nil {
			return err
		}
		return failDelivery(ctx, tx, foreign, sessionID, item, 100000)
	}); err != nil {
		t.Fatal(err)
	}
	got, err = getCommand(ctx, d.Reader(), own, item.ID)
	if err != nil || got.State != "sent" {
		t.Fatalf("foreign failure repair changed command: %+v %v", got, err)
	}
	var seen int64
	if err := d.Reader().QueryRowContext(ctx, "SELECT last_seen_ms FROM servers WHERE id=? AND session_id=?", own.ServerID, sessionID).Scan(&seen); err != nil || seen != 100000 {
		t.Fatalf("foreign activity or disconnect changed session: %d, %v", seen, err)
	}
}

func testDB(t *testing.T) *db.DB {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: clock.NewFake(time.Unix(100, 0))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('one','One','one',1,1), ('two','Two','two',1,1);
  INSERT INTO servers(id,workspace_id,name,created,updated) VALUES ('server','one','Server',1,1), ('other','two','Other',1,1);`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestS1_GW_6_LateCleanupOfReplacedSessionKeepsNewerClear(t *testing.T) {
	d := testDB(t)
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), "UPDATE servers SET token_hash=zeroblob(32), token_prefix='wta_12345678' WHERE id='server'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	g := New(d, clock.Real(), slog.Default())
	peer := Peer{ServerID: "server", WorkspaceID: "one"}
	// Session ids are taken at accept, so their order says nothing about the order of attach.
	older := &session{g: g, peer: peer, id: "01KDVZZZZZZZZZZZZZZZZZZZZZ"}
	newer := &session{g: g, peer: peer, id: "01KDV000000000000000000000"}
	for _, s := range []*session{older, newer} {
		if _, err := s.attach(t.Context(), proto.Hello{AgentVersion: "1.2.3", Capabilities: []string{}}); err != nil {
			t.Fatal(err)
		}
	}
	// The newer session closes first; the finish of the one it replaced lags behind.
	g.queueCleanup(newer.peer, newer.id, newer.attached)
	g.queueCleanup(older.peer, older.id, older.attached)
	if g.clearPending(t.Context()) {
		t.Fatal("a clear is left")
	}
	var connected int
	var id sql.NullString
	if err := d.Reader().QueryRowContext(t.Context(), "SELECT connected, session_id FROM servers WHERE id='server'").Scan(&connected, &id); err != nil {
		t.Fatal(err)
	}
	if connected != 0 || id.Valid {
		t.Fatalf("a closed server stays connected: connected=%d session=%v", connected, id)
	}
}

func TestS1_GW_6_CleanupQueueIsBoundedPerServer(t *testing.T) {
	g := New(nil, clock.Real(), slog.Default())
	for i := range 1000 {
		g.queueCleanup(Peer{ServerID: "a"}, fmt.Sprint(i), uint64(i+1))
		g.queueCleanup(Peer{ServerID: "b"}, fmt.Sprint(i), uint64(i+1))
	}
	g.cleanupMu.Lock()
	defer g.cleanupMu.Unlock()
	if len(g.cleanups) != 2 || g.cleanups["a"].id != "999" {
		t.Fatalf("cleanups = %v, want the newest session of each server", g.cleanups)
	}
}
