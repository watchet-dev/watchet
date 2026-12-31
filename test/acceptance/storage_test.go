//go:build itest

package acceptance

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
	"github.com/watchet-dev/watchet/test/hubtest"
)

func privateAudit(t *testing.T, h *hubtest.Hub, w workspace, actor string) {
	t.Helper()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(h.Dir, "watchet.db"), Clock: clock.Real(), NoCheckpointOnClose: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		return access.Audit(tx.Context(), tx, access.Entry{Actor: actor, Action: "fixture.private", WorkspaceID: &w.ID})
	}); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, file string) []byte {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustWrite(t *testing.T, file string, data []byte) {
	t.Helper()
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func dbQuery(t *testing.T, dir string, f func(context.Context, db.Querier) error) {
	t.Helper()
	if err := db.Inspect(t.Context(), filepath.Join(dir, "watchet.db"), f); err != nil {
		t.Fatal(err)
	}
}

func tableCounts(t *testing.T, dir string) [4]int {
	t.Helper()
	var users, workspaces, members, audit int
	dbQuery(t, dir, func(ctx context.Context, q db.Querier) error {
		return q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM workspaces),
			(SELECT count(*) FROM workspace_members), (SELECT count(*) FROM audit_log)`).
			Scan(&users, &workspaces, &members, &audit)
	})
	return [4]int{users, workspaces, members, audit}
}

func readArchive(t *testing.T, path string, canaries ...[]byte) selfbackup.Manifest {
	t.Helper()
	file := mustRead(t, path)
	refuseCanaries(t, "compressed archive", file, canaries...)
	gz, err := gzip.NewReader(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	var m selfbackup.Manifest
	for _, name := range []string{"manifest.json", "watchet.db"} {
		header, err := tr.Next()
		if err != nil || header.Name != name || header.Mode != 0o600 || header.Typeflag != tar.TypeReg {
			t.Fatalf("invalid archive entry for %s", name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		refuseCanaries(t, name, data, canaries...)
		if name == "manifest.json" {
			hubtest.Response{Body: data}.Decode(t, &m)
			if m.Format != 1 || m.LastMigration < 4 {
				t.Fatal("archive manifest format or database version invalid")
			}
		} else if sum := sha256.Sum256(data); m.DBSize != int64(len(data)) || m.DBSHA256 != hex.EncodeToString(sum[:]) {
			t.Fatal("archive database checksum or size mismatch")
		}
	}
	if _, err := tr.Next(); !errors.Is(err, io.EOF) {
		t.Fatal("archive has extra entries")
	}
	return m
}

func refuseCanaries(t *testing.T, where string, data []byte, values ...[]byte) {
	t.Helper()
	for i, value := range values {
		if len(value) == 0 || bytes.Contains(data, value) {
			t.Errorf("canary index %d matched in %s", i, where)
		}
	}
}

func keyCanaries(t *testing.T, file []byte) [][]byte {
	t.Helper()
	var values [][]byte
	for line := range strings.SplitSeq(string(file), "\n") {
		_, value, _ := strings.Cut(line, " ")
		if len(value) != 64 {
			continue
		}
		raw, err := hex.DecodeString(value)
		if err != nil {
			t.Fatal("invalid fixture keyring")
		}
		values = append(values, []byte(value), raw)
	}
	if len(values) == 0 {
		t.Fatal("keyring lacks key material")
	}
	return values
}

func TestS0_A7_BackupRestore(t *testing.T) {
	h, admin := running(t)
	w := createWorkspace(h, admin, "backup-probe")
	_ = inviteDeveloper(h, admin, w)
	invite := inviteToken(h, issueInvite(h, admin, w, hubtest.Password, "pending@acceptance.test", "observer"))
	r := h.Do(admin, "POST", api+"/self-backups", nil).Want(t, 201, "")
	var created struct{ Name string }
	r.Decode(t, &created)
	if !bytes.Contains(h.Do(admin, "GET", api+"/self-backups", nil).Want(t, 200, "").Body, []byte(created.Name)) {
		t.Fatal("created archive missing from backup list")
	}
	dest := t.TempDir()
	out := filepath.Join(dest, "cli.tar.gz")
	download := filepath.Join(dest, "download.tar.gz")
	cli(t, h, "", 0, "watchet-", "backup", "create", "--out", out)
	cli(t, h, "", 0, created.Name, "backup", "list")
	cli(t, h, "", 0, created.Name, "backup", "download", created.Name, "--out", download)
	cli(t, h, "", 1, "another Watchet", "backup", "restore", out)

	keys := mustRead(t, filepath.Join(h.Dir, "encryption.key"))
	known := keyCanaries(t, keys)
	for _, filename := range []string{download, out} {
		readArchive(t, filename, known...)
	}
	files, err := filepath.Glob(filepath.Join(h.Dir, "backups", "*.tar.gz"))
	if err != nil || len(files) != 2 {
		t.Fatal("missing locally stored archives")
	}
	for _, file := range files {
		readArchive(t, file, known...)
	}
	counts := tableCounts(t, h.Dir)
	// The archive precedes the create and download audit rows, so compare with the snapshot.
	counts[3] -= 2
	h.Stop()
	cli(t, h, "", 0, "rotated after this backup are valid again", "backup", "restore", out)
	if files, err := filepath.Glob(filepath.Join(h.Dir, "pre-restore-*.db")); err != nil || len(files) != 1 {
		t.Fatal("restore did not preserve replaced database")
	}
	h.StartReady(3 * time.Second)
	h.Do(admin, "GET", api+"/me", nil).Want(t, 401, "unauthenticated")
	h.Do(h.Client(), "POST", api+"/join/view", map[string]string{"token": invite}).Want(t, 410, "")
	counts[3]++
	if got := tableCounts(t, h.Dir); got != counts {
		t.Fatalf("restored counts %v, want %v", got, counts)
	}
	dbQuery(t, h.Dir, func(ctx context.Context, q db.Querier) error {
		var action string
		err := q.QueryRowContext(ctx, "SELECT action FROM audit_log ORDER BY id DESC LIMIT 1").Scan(&action)
		if err == nil && action != "hub.restored" {
			err = errors.New("missing restore audit")
		}
		return err
	})
	h.Stop()

	clean := hubtest.New(t, "watchet")
	mustWrite(t, filepath.Join(clean.Dir, "encryption.key"), keys)
	cli(t, clean, "", 0, "Restored ", "backup", "restore", out)
	clean.StartReady(3 * time.Second)
	clean.Login(clean.Client(), hubtest.Email, hubtest.Password).Want(t, 200, "")
	clean.Stop()

	wrong := hubtest.New(t, "watchet")
	wrong.StartReady(3 * time.Second)
	wrong.Stop()
	manifest := readArchive(t, out, known...)
	cli(t, wrong, "", 1, manifest.KeyIDs[0], "backup", "restore", out)
}

func cli(t *testing.T, h *hubtest.Hub, stdin string, want int, contains string, args ...string) string {
	t.Helper()
	out, stderr, status := h.CLI(stdin, args...)
	observed := out
	if want != 0 {
		observed = stderr
	}
	if status != want || !strings.Contains(observed, contains) {
		t.Fatalf("%s: exit %d (want %d), expected output marker %q", strings.Join(args, " "), status, want, contains)
	}
	return out
}

func latestMigration(t *testing.T) int64 {
	t.Helper()
	migrations, err := filepath.Glob("../../internal/hub/db/migrations/*.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatal("migration fixtures missing")
	}
	// The numbers may have gaps, so the count of the files says nothing. Glob sorts by name.
	var version int64
	if _, err := fmt.Sscanf(filepath.Base(migrations[len(migrations)-1]), "%d_", &version); err != nil {
		t.Fatal(err)
	}
	return version
}

func prepareVersion(t *testing.T, dir string, latest int) {
	t.Helper()
	uri := url.URL{Scheme: "file", Path: filepath.Join(dir, "watchet.db")}
	conn, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	migrations, err := filepath.Glob("../../internal/hub/db/migrations/*.sql")
	if err != nil || len(migrations) < latest {
		t.Fatal("migration fixtures missing")
	}
	source := fstest.MapFS{}
	for _, path := range migrations[:latest] {
		source[filepath.Base(path)] = &fstest.MapFile{Data: mustRead(t, path)}
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, conn, source, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), `INSERT INTO counters (name,value) VALUES ('upgrade-fixture',23)`); err != nil {
		t.Fatal(err)
	}
}

func verifyUpgrade(t *testing.T, dir string, version int64) {
	t.Helper()
	dbQuery(t, dir, func(ctx context.Context, q db.Querier) error {
		got, err := db.MigrationVersion(ctx, q)
		if err != nil || got != version {
			return fmt.Errorf("migration version %d, want %d: %w", got, version, err)
		}
		var n int
		err = q.QueryRowContext(ctx, "SELECT value FROM counters WHERE name='upgrade-fixture'").Scan(&n)
		if err != nil || n != 23 {
			return fmt.Errorf("fixture counter %d, want 23: %w", n, err)
		}
		return nil
	})
}

func TestS0_A10_S0_MIG_6_S0_RUN_3_Upgrade(t *testing.T) {
	t.Run("upgrade", func(t *testing.T) {
		h := hubtest.New(t, "watchet")
		prepareVersion(t, h.Dir, 3)
		h.StartReady(3 * time.Second)
		verifyUpgrade(t, h.Dir, latestMigration(t))
		h.Stop()
		files, err := filepath.Glob(filepath.Join(h.Dir, "pre-*-from-v3-*.db"))
		if err != nil || len(files) != 1 {
			t.Fatal("pre-migration snapshot missing")
		}
	})
	t.Run("failed-migration", func(t *testing.T) {
		h := hubtest.New(t, "watchet-failmigration")
		prepareVersion(t, h.Dir, 3)
		h.Start()
		if exit := h.Wait(10 * time.Second); exit != 1 {
			t.Fatalf("migration failure exit %d", exit)
		}
		files, err := filepath.Glob(filepath.Join(h.Dir, "pre-*-from-v3.db"))
		if err != nil || len(files) != 1 || !strings.Contains(h.Logs(), filepath.Base(files[0])) ||
			!strings.Contains(h.Logs(), "9999_fail.sql") {
			t.Fatal("failed migration or snapshot missing from log")
		}
		verifyUpgrade(t, h.Dir, latestMigration(t))
		if err := db.Inspect(t.Context(), files[0], func(ctx context.Context, q db.Querier) error {
			v, err := db.MigrationVersion(ctx, q)
			if err != nil || v != 3 {
				return fmt.Errorf("snapshot version %d, want 3: %w", v, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("future-version", func(t *testing.T) {
		h := hubtest.New(t, "watchet")
		prepareVersion(t, h.Dir, 4)
		path := filepath.Join(h.Dir, "watchet.db")
		conn, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = conn.ExecContext(t.Context(), "INSERT INTO goose_db_version(version_id,is_applied) VALUES (9999,1)")
		if err := errors.Join(err, conn.Close()); err != nil {
			t.Fatal(err)
		}
		wantStartupFailure(t, h, mustRead(t, path), "newer than binary")
	})
}

func wantStartupFailure(t *testing.T, h *hubtest.Hub, before []byte, line string) {
	t.Helper()
	h.Start()
	if exit := h.Wait(10 * time.Second); exit != 1 || !strings.Contains(h.Logs(), line) {
		t.Fatalf("startup exit %d, expected exit 1 and %q", exit, line)
	}
	if after := mustRead(t, filepath.Join(h.Dir, "watchet.db")); !bytes.Equal(after, before) {
		t.Fatal("failed startup changed database")
	}
}

func TestS0_RUN_3_InvalidStartupLeavesNoDatabase(t *testing.T) {
	t.Run("configuration", func(t *testing.T) {
		h := hubtest.New(t, "watchet")
		h.Env = []string{"WATCHET_HTTP=invalid"}
		h.Start()
		if exit := h.Wait(5 * time.Second); exit != 2 || !strings.Contains(h.Logs(), "WATCHET_HTTP") {
			t.Fatalf("invalid configuration exit %d, want 2 and config key in log", exit)
		}
		if _, err := os.Stat(filepath.Join(h.Dir, "watchet.db")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("invalid configuration created a database")
		}
	})
	t.Run("data-directory", func(t *testing.T) {
		h := hubtest.New(t, "watchet")
		if err := os.Chmod(h.Dir, 0o770); err != nil {
			t.Fatal(err)
		}
		h.Start()
		if exit := h.Wait(5 * time.Second); exit != 1 || !strings.Contains(h.Logs(), "writable") {
			t.Fatalf("insecure data directory exit %d, want 1", exit)
		}
		if _, err := os.Stat(filepath.Join(h.Dir, "watchet.db")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("insecure data directory received a database")
		}
	})
}

func TestS0_A11_S0_KEY_12_KeyRotation(t *testing.T) {
	h, _ := running(t)
	lockProbe := hubtest.New(t, "watchet")
	lockProbe.Dir = h.Dir
	wantStartupFailure(t, lockProbe, mustRead(t, filepath.Join(h.Dir, "watchet.db")), "another Watchet")
	h.Stop()
	path := filepath.Join(h.Dir, "encryption.key")
	key := mustRead(t, path)
	before := mustRead(t, filepath.Join(h.Dir, "watchet.db"))
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	wantStartupFailure(t, h, before, "chmod 600")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	wantStartupFailure(t, h, before, "encryption key missing")
	mustWrite(t, path, key)

	old := string(keyCanaries(t, key)[0])
	fresh := strings.TrimSpace(cli(t, h, "", 0, "", "key", "generate"))
	if bytes, err := hex.DecodeString(fresh); err != nil || len(bytes) != 32 || fresh == old {
		t.Fatal("key generate did not create a new 32-byte key")
	}
	h.Env = []string{"WATCHET_ENCRYPTION_KEY=" + fresh}
	wantStartupFailure(t, h, before, "does not match")
	h.Env = append(h.Env, "WATCHET_ENCRYPTION_KEYS_OLD="+old)
	h.StartReady(3 * time.Second)
	keys, err := secrets.LoadExisting(h.Dir, fresh, old, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	oldID := ""
	for _, kid := range keys.KIDs() {
		if kid != keys.ActiveID() {
			oldID = kid
		}
	}
	status := cli(t, h, "", 0, "settings.key_check "+keys.ActiveID(), "key", "status")
	if !slices.Contains(keys.KIDs(), oldID) || oldID == "" {
		t.Fatal("old key ID unavailable")
	}
	refuseCanaries(t, "key status", []byte(status), []byte(old), []byte(fresh))
	refuseCanaries(t, "startup logs", []byte(h.Logs()), []byte(old), []byte(fresh))
	c := h.Client()
	h.Login(c, hubtest.Email, hubtest.Password).Want(t, 200, "")
	system := h.Do(c, "GET", api+"/system", nil).Want(t, 200, "")
	refuseCanaries(t, "system", system.Body, []byte(old), []byte(fresh))
	cli(t, h, "", 1, "another Watchet", "key", "reencrypt")
	h.Stop()
	cli(t, h, "", 0, "", "key", "reencrypt")
	status = cli(t, h, "", 0, "settings.key_check "+keys.ActiveID(), "key", "status")
	if strings.Contains(status, "settings.key_check "+oldID) {
		t.Fatal("old key still in use")
	}
	h.Env = h.Env[:1]
	h.StartReady(3 * time.Second)
	h.Stop()
}
