package selfbackup_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
)

type capture struct{ a *app.App }

func (*capture) Name() string                                 { return "backup_fixture" }
func (m *capture) Register(a *app.App, _ *httpx.Router) error { m.a = a; return nil }
func (*capture) Start(context.Context) error                  { return nil }
func (*capture) Stop(context.Context) error                   { return nil }

func fixture(t *testing.T) (*apptest.Hub, *app.App) {
	t.Helper()
	m := new(capture)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(m), apptest.WithEnv(map[string]string{"WATCHET_MIN_FREE_MB": "0"}))
	if err := os.Chmod(m.a.Config.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return h, m.a
}

func unpack(t *testing.T, file string) (selfbackup.Manifest, []byte) {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	raw := make([][]byte, 0, 2)
	for _, name := range []string{"manifest.json", "watchet.db"} {
		h, err := tr.Next()
		if err != nil {
			t.Fatal(err)
		}
		if h.Name != name || h.Typeflag != tar.TypeReg || h.Mode != 0o600 {
			t.Fatalf("unexpected archive header %+v", h)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, data)
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("expected archive EOF, got %v", err)
	}
	var manifest selfbackup.Manifest
	if err := json.Unmarshal(raw[0], &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest, raw[1]
}

const backups = "/api/watchet/self-backups"

func TestS0_BAK_1_S0_BAK_2_S0_BAK_4_S0_BAK_5_S0_BAK_6_archive(t *testing.T) {
	h, a := fixture(t)
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	response := admin.Do("PATCH", "/api/watchet/settings", map[string]int{"self_backup_keep": 1})
	if response.Status() != 200 {
		t.Fatalf("settings: %d %s", response.Status(), response.Code())
	}
	r := admin.Do("POST", backups, nil)
	if r.Status() != 201 {
		t.Fatalf("create: %d %s", r.Status(), r.Code())
	}
	var info selfbackup.Info
	r.Decode(&info)
	original := info
	path := filepath.Join(a.Config.DataDir, "backups", info.Name)
	manifest, sqlite := unpack(t, path)
	current, err := db.MigrationVersion(t.Context(), a.DB.Reader())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(sqlite)
	if manifest.Format != 1 || manifest.DBSHA256 != hex.EncodeToString(sum[:]) || manifest.DBSize != int64(len(sqlite)) ||
		manifest.LastMigration != current || manifest.KeyID != a.Keys.ActiveID() || !slices.Contains(manifest.KeyIDs, a.Keys.ActiveID()) {
		t.Fatalf("unexpected manifest %+v", manifest)
	}
	keys, err := os.ReadFile(filepath.Join(a.Config.DataDir, "encryption.key"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(keys), "\n") {
		if key, ok := strings.CutPrefix(line, "active "); ok {
			raw, err := hex.DecodeString(key)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(sqlite), key) || strings.Contains(string(sqlite), string(raw)) {
				t.Fatal("backup contains key material")
			}
		}
	}
	if r := admin.Do("GET", backups+"/"+info.Name, nil); r.Status() != 404 {
		t.Fatalf("archive route returned %d", r.Status())
	}
	if err := os.WriteFile(filepath.Join(a.Config.DataDir, "backups", "unrelated.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.Jobs.RunNow(t.Context(), "selfbackup"); err != nil {
		t.Fatal(err)
	}
	r = admin.Do("GET", backups, nil)
	if r.Status() != 200 {
		t.Fatalf("list: %d %s", r.Status(), r.Code())
	}
	var list struct{ Items []selfbackup.Info }
	r.Decode(&list)
	if len(list.Items) != 1 || list.Items[0].Name == original.Name {
		t.Fatalf("retention failed: %+v", list)
	}
	unpack(t, filepath.Join(a.Config.DataDir, "backups", list.Items[0].Name))
	if _, err := os.Stat(filepath.Join(a.Config.DataDir, "backups", "unrelated.txt")); err != nil {
		t.Fatal(err)
	}
	if err := a.Jobs.RunNow(t.Context(), "selfbackup"); err != nil {
		t.Fatal(err)
	}
	after, err := a.SelfBackup.List()
	if err != nil || len(after) != 1 || !strings.HasSuffix(after[0].Name, "-3.tar.gz") {
		t.Fatalf("same-second retention: %v %v", after, err)
	}
	unpack(t, filepath.Join(a.Config.DataDir, "backups", after[0].Name))
	entries := h.Read(t, "SELECT actor,meta FROM audit_log WHERE action='selfbackup.create' ORDER BY id")
	if len(entries) != 3 || entries[1]["actor"] != "system" || !strings.Contains(entries[1]["meta"].(string), `"trigger":"schedule"`) {
		t.Fatal("missing schedule audit")
	}
}

func TestS0_BAK_3_diskRefusal(t *testing.T) {
	m := new(capture)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(m), apptest.WithEnv(map[string]string{
		"WATCHET_MIN_FREE_MB": "1048576", "WATCHET_BACKUP_MIN_FREE_GB": "1025",
	}))
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	r := admin.Do("POST", backups, nil)
	if r.Status() != 503 || r.Code() != "disk_low" {
		t.Fatalf("backup failure: %d %s", r.Status(), r.Code())
	}
	if _, err := os.Stat(filepath.Join(m.a.Config.DataDir, "backups")); !os.IsNotExist(err) {
		t.Fatal("backup wrote on disk-low refusal")
	}
}

func TestS0_BAK_3_S0_BAK_7_OversizeDatabaseIsRefused(t *testing.T) {
	h, a := fixture(t)
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	if r := admin.Do("PATCH", "/api/watchet/settings", map[string]int{"self_backup_keep": 1}); r.Status() != 200 {
		t.Fatalf("settings: %d %s", r.Status(), r.Code())
	}
	r := admin.Do("POST", backups, nil)
	if r.Status() != 201 {
		t.Fatalf("create: %d %s", r.Status(), r.Code())
	}
	var kept selfbackup.Info
	r.Decode(&kept)
	selfbackup.SetDatabaseLimit(t, 4096)
	if r := admin.Do("POST", backups, nil); r.Status() != 409 || r.Code() != "backup_too_large" {
		t.Fatalf("oversize create: %d %s", r.Status(), r.Code())
	}
	if err := a.Jobs.RunNow(t.Context(), "selfbackup"); err == nil {
		t.Fatal("the scheduled oversize backup succeeded")
	}
	list, err := a.SelfBackup.List()
	if err != nil || len(list) != 1 || list[0].Name != kept.Name {
		t.Fatalf("the restorable archive was not kept: %+v %v", list, err)
	}
	entries, err := os.ReadDir(filepath.Join(a.Config.DataDir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".backup-") {
			t.Fatalf("staging left behind: %s", entry.Name())
		}
	}
	if rows := h.Read(t, "SELECT id FROM audit_log WHERE action='selfbackup.create'"); len(rows) != 1 {
		t.Fatalf("refused backups were audited: %d rows", len(rows))
	}
}

func TestS0_BAK_7_S0_BAK_8_S0_BAK_9_restore(t *testing.T) {
	h, a := fixture(t)
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	if r := admin.Do("POST", backups, nil); r.Status() != 201 {
		t.Fatalf("create: %d %s", r.Status(), r.Code())
	}
	archives, err := a.SelfBackup.List()
	if err != nil || len(archives) != 1 {
		t.Fatalf("backup list: %v %v", archives, err)
	}
	archive := filepath.Join(a.Config.DataDir, "backups", archives[0].Name)
	unpack(t, archive)
	dest := t.TempDir()
	if err := os.Chmod(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	wrongDir := t.TempDir()
	wrongKeys, err := secrets.Load(wrongDir, "", "", "", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if err := selfbackup.Restore(ctx, dest, archive, wrongKeys, nil, io.Discard); err == nil || !strings.Contains(err.Error(), a.Keys.ActiveID()) {
		t.Fatalf("restore with wrong key: %v", err)
	}
	if err := selfbackup.Restore(ctx, dest, archive, a.Keys, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dest, "watchet.db")
	d, err := db.Open(ctx, db.Options{Path: path, Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	var sessionCount int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM sessions").Scan(&sessionCount); err != nil || sessionCount != 0 {
		t.Fatalf("sessions=%d err=%v", sessionCount, err)
	}
	var auditCount int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE action='hub.restored' AND actor='cli'").Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("restore audit=%d err=%v", auditCount, err)
	}
	if err := d.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := selfbackup.Restore(ctx, dest, archive, a.Keys, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	replaced, err := filepath.Glob(filepath.Join(dest, "pre-restore-*.db"))
	if err != nil || len(replaced) != 1 {
		t.Fatalf("replacement snapshot: %v %v", replaced, err)
	}
}

func TestS0_BAK_3_exclusiveBackupLock(t *testing.T) {
	h, a := fixture(t)
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	dir := filepath.Join(a.Config.DataDir, "backups")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".backup.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	r := admin.Do("POST", backups, nil)
	if r.Status() != 409 || r.Code() != "backup_running" {
		t.Fatalf("second backup: %d %s", r.Status(), r.Code())
	}
}

func TestS0_BAK_8_hooksAndInvites(t *testing.T) {
	h, a := fixture(t)
	s := h.Seed()
	invite := s.Dev.Do("POST", "/api/watchet/w/"+s.W.Slug+"/invites", map[string]string{"email": "fixture-invite@test.local", "role": "observer"}, apptest.Confirm("invite.create", s.W.ID))
	if invite.Status() != 201 {
		t.Fatalf("invite: %d %s", invite.Status(), invite.Code())
	}
	ctx := t.Context()
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO counters(name,value) VALUES ('restore_fixture',24)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if r := s.Adm.Do("POST", backups, nil); r.Status() != 201 {
		t.Fatalf("create: %d %s", r.Status(), r.Code())
	}
	items, err := a.SelfBackup.List()
	if err != nil || len(items) != 1 {
		t.Fatalf("backup list: %v %v", items, err)
	}
	archive := filepath.Join(a.Config.DataDir, "backups", items[0].Name)
	unpack(t, archive)
	liveLock, err := db.LockDataDir(a.Config.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := selfbackup.Restore(ctx, a.Config.DataDir, archive, a.Keys, nil, io.Discard); err == nil {
		t.Fatal("restore bypassed the data-dir lock")
	}
	if err := liveLock.Close(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.DB.Snapshot(ctx, filepath.Join(dir, "watchet.db")); err != nil {
		t.Fatal(err)
	}
	recovery := selfbackup.New(dir, nil, a.Keys, h.Clock(), nil)
	for _, label := range []string{"first hook", "second hook"} {
		if err := recovery.OnRestore(func(ctx context.Context, tx *db.Tx, out io.Writer) error {
			var open int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM invites WHERE revoked_ms IS NULL").Scan(&open); err != nil {
				return err
			}
			if open != 0 {
				return fmt.Errorf("open invites during restore: %d", open)
			}
			_, err := fmt.Fprintln(out, label)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	recovery.Freeze()
	var report bytes.Buffer
	if err := recovery.Restore(ctx, archive, &report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "first hook\nsecond hook\n") || !strings.Contains(report.String(), "DSN keys") {
		t.Fatal("restore report missing ordered hooks or reminder")
	}
	if err := db.Inspect(ctx, filepath.Join(dir, "watchet.db"), func(ctx context.Context, q db.Querier) error {
		var counter int
		if err := q.QueryRowContext(ctx, "SELECT value FROM counters WHERE name='restore_fixture'").Scan(&counter); err != nil {
			return err
		}
		if counter != 10024 {
			return fmt.Errorf("restored counter = %d", counter)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreAdvancesPastReplacedCounter(t *testing.T) {
	h, a := fixture(t)
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	ctx := t.Context()
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO counters(name,value) VALUES ('advanced_fixture',1)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if r := admin.Do("POST", backups, nil); r.Status() != 201 {
		t.Fatalf("create: %d %s", r.Status(), r.Code())
	}
	items, err := a.SelfBackup.List()
	if err != nil || len(items) != 1 {
		t.Fatalf("backup list: %v %v", items, err)
	}
	archive := filepath.Join(a.Config.DataDir, "backups", items[0].Name)
	unpack(t, archive)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE counters SET value=10002 WHERE name='advanced_fixture'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(dir, "watchet.db")
	if err := a.DB.Snapshot(ctx, current); err != nil {
		t.Fatal(err)
	}
	if err := selfbackup.Restore(ctx, dir, archive, a.Keys, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := db.Inspect(ctx, current, func(ctx context.Context, q db.Querier) error {
		var count int
		if err := q.QueryRowContext(ctx, "SELECT value FROM counters WHERE name='advanced_fixture'").Scan(&count); err != nil {
			return err
		}
		if count != 10003 {
			return fmt.Errorf("restored counter = %d", count)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS0_BAK_1_concurrentSnapshot(t *testing.T) {
	h, a := fixture(t)
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	ctx := t.Context()
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO counters(name,value) VALUES ('snapshot_a',1),('snapshot_b',1)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error, 1)
	go func() {
		for range 25 {
			if err := a.DB.Write(ctx, func(tx *db.Tx) error {
				_, err := tx.ExecContext(ctx, "UPDATE counters SET value=value+1 WHERE name IN ('snapshot_a','snapshot_b')")
				return err
			}); err != nil {
				wrote <- err
				return
			}
		}
		wrote <- nil
	}()
	response := admin.Do("POST", backups, nil)
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	if response.Status() != 201 {
		t.Fatalf("backup: %d %s", response.Status(), response.Code())
	}
	var item selfbackup.Info
	response.Decode(&item)
	_, payload := unpack(t, filepath.Join(a.Config.DataDir, "backups", item.Name))
	path := filepath.Join(t.TempDir(), "watchet.db")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.Inspect(ctx, path, func(ctx context.Context, q db.Querier) error {
		var low, high int
		if err := q.QueryRowContext(ctx, "SELECT min(value),max(value) FROM counters").Scan(&low, &high); err != nil {
			return err
		}
		if low != high || low < 1 || low > 26 {
			return fmt.Errorf("inconsistent snapshot counters: %d, %d", low, high)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestS2_DB_0_S2_DB_2_S2_6_RestoreSiteHeaders(t *testing.T) {
	_, a := fixture(t)
	ctx := t.Context()
	const id = "site-fixture"
	const canary = "fake-site-header-canary"
	plain := []byte(`{"X-Canary":"` + canary + `"}`)
	envelope, err := a.Keys.Seal("sites", "headers", id, plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO workspaces(id,slug,name,created,updated)
 VALUES ('site-fixture-ws','site-fixture','Site fixture',1,1)`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO sites(id,workspace_id,name,url,headers,check_ssl,created,updated)
 VALUES (?,'site-fixture-ws','Site','https://example.test',?,1,1,1)`, id, envelope)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	info, err := a.SelfBackup.Create(ctx, "cli")
	if err != nil {
		t.Fatal(err)
	}
	check := func(where string, data []byte) {
		t.Helper()
		if bytes.Contains(data, []byte(canary)) {
			t.Errorf("plaintext header in %s", where)
		}
	}
	archive := filepath.Join(a.Config.DataDir, "backups", info.Name)
	_, image := unpack(t, archive)
	check("backup snapshot", image)
	for _, name := range []string{"watchet.db", "watchet.db-wal"} {
		raw, err := os.ReadFile(filepath.Join(a.Config.DataDir, name))
		if err != nil {
			t.Fatal(err)
		}
		check(name, raw)
	}
	dest := t.TempDir()
	if err := os.Chmod(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := selfbackup.Restore(ctx, dest, archive, a.Keys, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := db.Inspect(ctx, filepath.Join(dest, "watchet.db"), func(ctx context.Context, q db.Querier) error {
		var restored string
		if err := q.QueryRowContext(ctx, "SELECT headers FROM sites WHERE id=?", id).Scan(&restored); err != nil {
			return err
		}
		got, err := a.Keys.Open("sites", "headers", id, restored)
		if err != nil || !bytes.Equal(got, plain) {
			return errors.New("restored header could not be decrypted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
