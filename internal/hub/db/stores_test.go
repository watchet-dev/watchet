package db_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/settings/counters"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func storeFixture(t *testing.T) (*db.DB, *clock.Fake, context.Context) {
	t.Helper()
	dir := t.TempDir()
	f := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 123e6, time.UTC))
	// A guard against hangs, not a speed limit: under -race on CI one SQLite write takes about 0.1 s, so 100 of
	// them in TestS0_STORE_4_ConcurrentCounters outlast 5 s.
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	t.Cleanup(cancel)
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: f})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if err := d.Close(closeCtx); err != nil {
			t.Error(err)
		}
	})
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	return d, f, ctx
}

func TestS0_STORE_2_StoreTimestamps(t *testing.T) {
	t.Parallel()
	d, f, ctx := storeFixture(t)
	userID, wsID, sessionID, inviteID := db.NewID(f), db.NewID(f), db.NewID(f), db.NewID(f)
	hash := [32]byte{1}
	inviteHash := [32]byte{2}
	var auditID int64
	start := f.Now().UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		f.Advance(time.Hour)
		value, err := settings.Get(ctx, tx)
		if err != nil {
			return err
		}
		value.PublicURL = "https://hub.test"
		for _, write := range []func() error{
			func() error {
				return users.Create(ctx, tx, users.NewUser{ID: userID, Email: "fixture@test.local", PasswordHash: "$argon2id$fixture", Name: "Fixture", TZ: "UTC", Lang: "en"})
			},
			func() error { return workspaces.Create(ctx, tx, wsID, "One", "one") },
			func() error { return workspaces.AddMember(ctx, tx, wsID, userID, "developer") },
			func() error {
				return auth.CreateSession(ctx, tx, auth.NewSession{ID: sessionID, UserID: userID, TokenHash: hash})
			},
			func() error {
				return workspaces.CreateInvite(ctx, tx, workspaces.NewInvite{ID: inviteID, Kind: workspaces.InviteWorkspace, WorkspaceID: &wsID, CreatedBy: userID, Email: "invitee@test.local", Role: "observer", TokenHash: inviteHash})
			},
			func() error { return settings.Save(ctx, tx, value) },
		} {
			if err := write(); err != nil {
				return err
			}
		}
		auditID, err = access.InsertAudit(ctx, tx, access.NewAuditEntry{WorkspaceID: &wsID, Actor: userID, Action: "workspace.create", Meta: "{}"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	user, err := users.ByEmail(ctx, d.Reader(), "fixture@test.local")
	if err != nil || user.Created != start || user.Updated != start {
		t.Fatalf("user = %+v, %v", user, err)
	}
	ws, err := workspaces.ByID(ctx, d.Reader(), wsID)
	if err != nil || ws.Created != start || ws.Updated != start {
		t.Fatalf("workspace = %+v, %v", ws, err)
	}
	member, err := workspaces.MemberByID(ctx, d.Reader(), wsID, userID)
	if err != nil || member.Created != start || member.Updated != start {
		t.Fatalf("member = %+v, %v", member, err)
	}
	session, err := auth.SessionByHash(ctx, d.Reader(), hash)
	if err != nil || session.CreatedMS != start || session.LastSeenMS != start ||
		session.ExpiresMS != start+(30*24*time.Hour).Milliseconds() || session.IdleExpiresMS != start+(14*24*time.Hour).Milliseconds() {
		t.Fatalf("session timestamps did not come from tx.Now: %v", err)
	}
	invite, err := workspaces.InviteByID(ctx, d.Reader(), wsID, inviteID)
	if err != nil || invite.CreatedMS != start || invite.ExpiresMS != start+(7*24*time.Hour).Milliseconds() {
		t.Fatalf("invite timestamps did not come from tx.Now: %v", err)
	}
	value, err := settings.Get(ctx, d.Reader())
	if err != nil || value.Updated != start || value.PublicURL != "https://hub.test" {
		t.Fatalf("settings update = %v", err)
	}
	audit, err := access.WorkspaceAuditByID(ctx, d.Reader(), wsID, auditID)
	if err != nil || audit.TimestampMS != start {
		t.Fatalf("audit timestamp did not come from tx.Now: %v", err)
	}
}

func TestS0_STORE_3_WorkspaceIsolation(t *testing.T) {
	t.Parallel()
	d, f, ctx := storeFixture(t)
	wsA, wsB, userID, invID := db.NewID(f), db.NewID(f), db.NewID(f), db.NewID(f)
	hash := [32]byte{7}
	var entryID int64
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := users.Create(ctx, tx, users.NewUser{ID: userID, Email: "owner@test.local", PasswordHash: "$argon2id$fixture", Name: "Owner", TZ: "UTC", Lang: "en"}); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, wsA, "Workspace A", "ws-a"); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, wsB, "Workspace B", "ws-b"); err != nil {
			return err
		}
		if err := workspaces.AddMember(ctx, tx, wsA, userID, "developer"); err != nil {
			return err
		}
		if err := workspaces.CreateInvite(ctx, tx, workspaces.NewInvite{ID: invID, Kind: workspaces.InviteWorkspace, WorkspaceID: &wsA, Email: "reader@test.local", Role: "observer", TokenHash: hash, CreatedBy: userID}); err != nil {
			return err
		}
		var err error
		entryID, err = access.InsertAudit(ctx, tx, access.NewAuditEntry{WorkspaceID: &wsA, Actor: userID, Action: "invite.create", Meta: "{}"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for name, lookup := range map[string]func() error{
		"member":         func() error { _, err := workspaces.MemberByID(ctx, d.Reader(), wsB, userID); return err },
		"invite":         func() error { _, err := workspaces.InviteByID(ctx, d.Reader(), wsB, invID); return err },
		"audit":          func() error { _, err := access.WorkspaceAuditByID(ctx, d.Reader(), wsB, entryID); return err },
		"member details": func() error { _, err := workspaces.ReadMember(ctx, d.Reader(), wsB, userID); return err },
		"open invite": func() error {
			_, _, err := workspaces.OpenInvite(ctx, d.Reader(), &wsB, "reader@test.local")
			return err
		},
		"member role": func() error {
			return d.Write(ctx, func(tx *db.Tx) error { return workspaces.SetMemberRole(ctx, tx, wsB, userID, "observer") })
		},
		"member remove": func() error {
			return d.Write(ctx, func(tx *db.Tx) error { return workspaces.RemoveMember(ctx, tx, wsB, userID) })
		},
		"invite accept": func() error {
			return d.Write(ctx, func(tx *db.Tx) error { return workspaces.AcceptInvite(ctx, tx, &wsB, invID, userID, nil) })
		},
		"invite revoke": func() error {
			return d.Write(ctx, func(tx *db.Tx) error { return workspaces.RevokeInvite(ctx, tx, &wsB, invID) })
		},
	} {
		if err := lookup(); !errors.Is(err, db.ErrNotFound) {
			t.Errorf("%s from another workspace = %v, want ErrNotFound", name, err)
		}
	}
	for _, ws := range []struct {
		id   string
		want int
	}{{wsA, 1}, {wsB, 0}} {
		members, err := workspaces.ListMembers(ctx, d.Reader(), ws.id, "", "", 10)
		if err != nil || len(members) != ws.want {
			t.Errorf("members of %s = %d, %v; want %d", ws.id, len(members), err, ws.want)
		}
		invites, err := workspaces.ListInvites(ctx, d.Reader(), ws.id, f.Now().UnixMilli(), math.MaxInt64, "~", 10)
		if err != nil || len(invites) != ws.want {
			t.Errorf("invites of %s = %d, %v; want %d", ws.id, len(invites), err, ws.want)
		}
		developers, err := workspaces.CountDevelopers(ctx, d.Reader(), ws.id)
		if err != nil || developers != int64(ws.want) {
			t.Errorf("developers of %s = %d, %v; want %d", ws.id, developers, err, ws.want)
		}
	}
	got, err := workspaces.InviteByHash(ctx, d.Reader(), hash)
	if err != nil || got.WorkspaceID == nil || *got.WorkspaceID != wsA || got.ID != invID {
		t.Fatalf("invite hash lookup: %v", err)
	}
	if _, err := workspaces.InviteByHash(ctx, d.Reader(), [32]byte{8}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unknown hash: %v", err)
	}
	member, err := workspaces.MemberByID(ctx, d.Reader(), wsA, userID)
	if err != nil || member.Role != "developer" {
		t.Fatalf("original membership changed: %+v, %v", member, err)
	}
	invite, err := workspaces.InviteByID(ctx, d.Reader(), wsA, invID)
	if err != nil || invite.RevokedMS != nil || invite.AcceptedMS != nil {
		t.Fatalf("original invite changed: %v", err)
	}
}

func TestS0_STORE_4_ConcurrentCounters(t *testing.T) {
	t.Parallel()
	d, _, ctx := storeFixture(t)
	var wg sync.WaitGroup
	values := make(chan int64, 100)
	for range 100 {
		wg.Go(func() {
			var value int64
			err := d.Write(ctx, func(tx *db.Tx) error {
				var err error
				value, err = counters.Next(ctx, tx, "sample")
				return err
			})
			if err != nil {
				t.Error(err)
				return
			}
			values <- value
		})
	}
	wg.Wait()
	close(values)
	seen := make(map[int64]bool)
	for value := range values {
		if value < 1 || value > 100 || seen[value] {
			t.Errorf("unexpected counter value %d", value)
		}
		seen[value] = true
	}
	if len(seen) != 100 {
		t.Errorf("distinct counter values = %d, want 100", len(seen))
	}
	abort := errors.New("rolled back allocation")
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := counters.Next(ctx, tx, "sample")
		return errors.Join(err, abort)
	}); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		next, err := counters.Next(ctx, tx, "sample")
		if err == nil && next != 101 {
			return fmt.Errorf("next = %d, want 101", next)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS0_STORE_2_UpdatesUseTransactionTime(t *testing.T) {
	t.Parallel()
	d, f, ctx := storeFixture(t)
	userID, wsID, sessionID := db.NewID(f), db.NewID(f), db.NewID(f)
	workspaceInvite, hubInvite, revokeInvite := db.NewID(f), db.NewID(f), db.NewID(f)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := users.Create(ctx, tx, users.NewUser{ID: userID, Email: "fixture@test.local", PasswordHash: "$argon2id$fixture", Name: "Fixture", TZ: "UTC", Lang: "en"}); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, wsID, "One", "one"); err != nil {
			return err
		}
		if err := auth.CreateSession(ctx, tx, auth.NewSession{ID: sessionID, UserID: userID, TokenHash: [32]byte{8}}); err != nil {
			return err
		}
		for _, invite := range []workspaces.NewInvite{
			{ID: workspaceInvite, Kind: workspaces.InviteWorkspace, WorkspaceID: &wsID, Email: "fixture@test.local", Role: "developer", CreatedBy: userID, TokenHash: [32]byte{9}},
			{ID: hubInvite, Kind: workspaces.InviteNewWorkspace, Email: "fixture@test.local", Role: "owner", CreatedBy: userID, TokenHash: [32]byte{10}},
			{ID: revokeInvite, Kind: workspaces.InviteNewWorkspace, Email: "reader@test.local", Role: "owner", CreatedBy: userID, TokenHash: [32]byte{11}},
		} {
			if err := workspaces.CreateInvite(ctx, tx, invite); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.Advance(time.Hour)
	now := f.Now().UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		f.Advance(time.Hour)
		for _, write := range []func() error{
			func() error { return users.SetProfile(ctx, tx, userID, "Renamed", "UTC", "ru") },
			func() error { return users.SetPassword(ctx, tx, userID, "$argon2id$replacement") },
			func() error { return users.SetAdmin(ctx, tx, userID, true) },
			func() error { return users.SetDisabled(ctx, tx, userID, true) },
			func() error { return workspaces.Rename(ctx, tx, wsID, "Renamed") },
			func() error { return workspaces.SetStatus(ctx, tx, wsID, workspaces.Deleted) },
			func() error { return settings.SetKeyCheck(ctx, tx, "fixture-envelope") },
			func() error { return auth.TouchSession(ctx, tx, userID, sessionID) },
			func() error { return auth.RevokeSession(ctx, tx, userID, sessionID) },
			func() error { return workspaces.AcceptInvite(ctx, tx, &wsID, workspaceInvite, userID, nil) },
			func() error { return workspaces.AcceptInvite(ctx, tx, nil, hubInvite, userID, &wsID) },
			func() error { return workspaces.RevokeInvite(ctx, tx, nil, revokeInvite) },
		} {
			if err := write(); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	q := d.Reader()
	u, err := users.ByID(ctx, q, userID)
	if err != nil || u.Updated != now || u.Name != "Renamed" || u.Lang != "ru" || !u.Disabled || !u.IsAdmin || u.PasswordHash != "$argon2id$replacement" {
		t.Fatal("user edits did not use transaction timestamp or supplied fields")
	}
	w, err := workspaces.BySlug(ctx, q, "one")
	if err != nil || w.Updated != now || w.Name != "Renamed" || w.Status != workspaces.Deleted ||
		w.PurgeAt == nil || *w.PurgeAt != now+(7*24*time.Hour).Milliseconds() {
		t.Fatalf("workspace update = %+v, %v", w, err)
	}
	s, err := auth.SessionByID(ctx, q, userID, sessionID)
	if err != nil || s.LastSeenMS != now || s.IdleExpiresMS != now+(14*24*time.Hour).Milliseconds() ||
		s.RevokedMS == nil || *s.RevokedMS != now {
		t.Fatal("session timestamps did not use transaction time")
	}
	i, err := workspaces.InviteByID(ctx, q, wsID, workspaceInvite)
	if err != nil || i.AcceptedMS == nil || *i.AcceptedMS != now || i.AcceptedBy == nil || *i.AcceptedBy != userID {
		t.Fatal("workspace invite was not marked accepted at transaction time")
	}
	i, err = workspaces.HubInviteByID(ctx, q, hubInvite)
	if err != nil || i.AcceptedMS == nil || *i.AcceptedMS != now || i.WorkspaceID == nil || *i.WorkspaceID != wsID {
		t.Fatal("hub invite was not marked accepted at transaction time")
	}
	i, err = workspaces.HubInviteByID(ctx, q, revokeInvite)
	if err != nil || i.RevokedMS == nil || *i.RevokedMS != now {
		t.Fatal("hub invite was not marked revoked at transaction time")
	}
	value, err := settings.Get(ctx, q)
	if err != nil || value.Updated != now || value.KeyCheck != "fixture-envelope" {
		t.Fatal("key check did not use transaction time")
	}
}

func TestAuditMetaMustBeAnObject(t *testing.T) {
	t.Parallel()
	d, _, ctx := storeFixture(t)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		entry := access.NewAuditEntry{Actor: "system", Action: "fixture.audit", Meta: "[]"}
		_, err := access.InsertAudit(ctx, tx, entry)
		return err
	}); err == nil {
		t.Fatal("audit store accepted a JSON array")
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := access.InsertAudit(ctx, tx, access.NewAuditEntry{Actor: "system", Action: "fixture.audit"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var meta string
	if err := d.Reader().QueryRowContext(ctx, "SELECT meta FROM audit_log").Scan(&meta); err != nil || meta != "{}" {
		t.Fatalf("empty audit metadata was not stored as an object: %v", err)
	}
}
