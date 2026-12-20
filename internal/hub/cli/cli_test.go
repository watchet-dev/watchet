package cli_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/cli"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

func TestS0_HLT_4_healthcheck(t *testing.T) {
	var good atomic.Bool
	good.Store(true)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/watchet/health" {
			t.Error("wrong health path")
		}
		if !good.Load() {
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"ok":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	_, port, err := net.SplitHostPort(s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	opts := func(key string) (string, bool) {
		if key == "WATCHET_HTTP" {
			return "[::]:" + port, true
		}
		return "", false
	}
	run := func() int {
		return cli.Run(t.Context(), []string{"healthcheck"}, opts, strings.NewReader(""), new(bytes.Buffer), new(bytes.Buffer))
	}
	if got := run(); got != 0 {
		t.Fatalf("healthy exit = %d", got)
	}
	good.Store(false)
	if got := run(); got != 1 {
		t.Fatalf("unhealthy exit = %d", got)
	}
	s.Close()
	if got := run(); got != 1 {
		t.Fatalf("stopped exit = %d", got)
	}
}

type capture struct{ a *app.App }

func (*capture) Name() string                                 { return "cli_fixture" }
func (m *capture) Register(a *app.App, _ *httpx.Router) error { m.a = a; return nil }
func (*capture) Start(context.Context) error                  { return nil }
func (*capture) Stop(context.Context) error                   { return nil }

func TestS0_CLI_2_S0_CLI_3_S0_AUTH_10_liveUserRecovery(t *testing.T) {
	fixture := new(capture)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture))
	s := h.Seed()
	run := func(input string, want int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		args = append(args, "--dir", fixture.a.Config.DataDir)
		if got := cli.Run(t.Context(), args, func(string) (string, bool) { return "", false }, strings.NewReader(input), &out, &errOut); got != want {
			t.Fatalf("exit %d, want %d: %s", got, want, errOut.String())
		}
		return out.String()
	}
	run("", 2, "user", "reset-password", "dev@test.local", "password-in-argv")
	const newPassword = "new fixture password"
	run(newPassword+"\n", 0, "user", "reset-password", "dev@test.local", "--password-stdin")
	if got := s.Dev.Do("GET", "/api/watchet/me", nil).Status(); got != 401 {
		t.Fatalf("old session: %d", got)
	}
	dev := h.Login("dev@test.local", newPassword)
	run("", 0, "user", "disable", "dev@test.local")
	if got := dev.Do("GET", "/api/watchet/me", nil).Status(); got != 401 {
		t.Fatalf("disabled session: %d", got)
	}
	run("", 1, "user", "disable", apptest.AdminEmail)
	if rows := h.Read(t, "SELECT id FROM audit_log WHERE actor='cli' AND action IN ('user.reset_password','user.disable')"); len(rows) != 2 {
		t.Fatalf("CLI audit rows=%d", len(rows))
	}
	if out := run("", 0, "user", "list"); !strings.Contains(out, "dev@test.local") || strings.Contains(out, "argon2id") {
		t.Fatal("unexpected user list")
	}
}

func TestS0_BAK_10_download(t *testing.T) {
	fixture := new(capture)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture), apptest.WithEnv(map[string]string{"WATCHET_MIN_FREE_MB": "0"}))
	a := h.Login(apptest.AdminEmail, apptest.Password)
	if r := a.Do("POST", "/api/watchet/self-backups", nil); r.Status() != 201 {
		t.Fatalf("backup: %d %s", r.Status(), r.Code())
	}
	var response struct{ Items []struct{ Name string } }
	a.Do("GET", "/api/watchet/self-backups", nil).Decode(&response)
	dest := filepath.Join(t.TempDir(), "output.tar.gz")
	run := func(name string, want int, rest ...string) {
		t.Helper()
		var errOut bytes.Buffer
		args := append([]string{"backup", "download", name, "--out", dest, "--dir", fixture.a.Config.DataDir}, rest...)
		if got := cli.Run(t.Context(), args, func(string) (string, bool) { return "", false }, strings.NewReader(""), new(bytes.Buffer), &errOut); got != want {
			t.Fatalf("exit %d, want %d: %s", got, want, errOut.String())
		}
	}
	name := response.Items[0].Name
	run("../"+name, 2)
	run(name, 0)
	run(name, 1)
	run(name, 0, "--force")
	if info, err := os.Stat(dest); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("download mode: %v %v", info, err)
	}
	if rows := h.Read(t, "SELECT id FROM audit_log WHERE action='selfbackup.download' AND actor='cli'"); len(rows) != 2 {
		t.Fatal("download audit mismatch")
	}
}

func TestS0_KEY_11_S4_DB_6_rotation(t *testing.T) {
	fixture := new(capture)
	old := strings.Repeat("ab", 32)
	_ = apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture), apptest.WithEnv(map[string]string{
		"WATCHET_MIN_FREE_MB": "0", "WATCHET_ENCRYPTION_KEY": old,
	}))
	a := fixture.a
	var replacement bytes.Buffer
	exit := cli.Run(t.Context(), []string{"key", "generate"}, func(string) (string, bool) { return "", false }, strings.NewReader(""), &replacement, io.Discard)
	newKey := strings.TrimSpace(replacement.String())
	if key, err := hex.DecodeString(newKey); exit != 0 || err != nil || len(key) != 32 {
		t.Fatal("key generate did not produce a key")
	}
	fresh := t.TempDir()
	if err := os.Chmod(fresh, 0o700); err != nil {
		t.Fatal(err)
	}
	// A hub channel config is sealed too; the CLI must see and rotate it (S1-DB-2).
	sealed, err := a.Keys.Seal("notification_channels", "config", "cli-ch", []byte(`{"chat_id":1}`))
	if err != nil {
		t.Fatal(err)
	}
	hashKey := bytes.Repeat([]byte{42}, 32)
	hashEnvelope, err := a.Keys.Seal("error_projects", "user_hash_key", "cli-project", hashKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Keys.Open("error_projects", "user_hash_key", "different-project", hashEnvelope); err == nil {
		t.Fatal("hash key opened with another project id")
	}
	if err := a.DB.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `INSERT INTO notification_channels (id, name, type, config, created, updated)
			VALUES ('cli-ch', 'Ops', 'telegram', ?, 0, 0)`, sealed)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(tx.Context(), `INSERT INTO error_projects
			(id, workspace_id, int_id, name, public_key, user_hash_key, created, updated)
			SELECT 'cli-project', id, 1, 'Errors', printf('%032d', 0), ?, 0, 0 FROM workspaces WHERE slug='ws'`, hashEnvelope)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(fresh, "watchet.db")
	if err := a.DB.Snapshot(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	env := func(key string) (string, bool) {
		switch key {
		case "WATCHET_ENCRYPTION_KEY":
			return newKey, true
		case "WATCHET_ENCRYPTION_KEYS_OLD":
			return old, true
		}
		return "", false
	}
	keys, err := secrets.LoadExisting(fresh, newKey, old, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if err := app.RegisterSecrets(keys); err != nil {
		t.Fatal(err)
	}
	run := func(verb string, want int) string {
		t.Helper()
		var out, errors bytes.Buffer
		if got := cli.Run(t.Context(), []string{"key", verb, "--dir", fresh}, env, strings.NewReader(""), &out, &errors); got != want {
			t.Fatalf("key %s exit=%d: %s", verb, got, errors.String())
		}
		return out.String()
	}
	lock, err := db.LockDataDir(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if out := run("status", 0); !strings.Contains(out, "settings.key_check "+a.Keys.ActiveID()) ||
		!strings.Contains(out, "notification_channels.config "+a.Keys.ActiveID()+" 1") ||
		!strings.Contains(out, "error_projects.user_hash_key "+a.Keys.ActiveID()+" 1") {
		t.Fatal("old key usage missing")
	}
	run("reencrypt", 1)
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	run("reencrypt", 0)
	out := run("status", 0)
	stale := false
	for _, line := range strings.Split(out, "\n") {
		// usage lines are "table.column kid rows"; the kids line may list the old key in any position
		stale = stale || strings.Contains(line, ".") && strings.Contains(line, " "+a.Keys.ActiveID()+" ")
	}
	if !strings.Contains(out, "settings.key_check "+keys.ActiveID()) || stale ||
		!strings.Contains(out, "notification_channels.config "+keys.ActiveID()+" 1") ||
		!strings.Contains(out, "error_projects.user_hash_key "+keys.ActiveID()+" 1") {
		t.Fatalf("key usage did not rotate:\n%s", out)
	}
	if !strings.Contains(out, "active "+keys.ActiveID()+"\n") ||
		!strings.Contains(out, "kids "+strings.Join(keys.KIDs(), " ")+"\n") || len(keys.KIDs()) != 2 {
		t.Fatalf("key status lacks the active kid or the kid list:\n%s", out)
	}
	var actor, target, meta string
	if err := db.Inspect(t.Context(), path, func(ctx context.Context, q db.Querier) error {
		var rotated string
		if err := q.QueryRowContext(ctx, "SELECT user_hash_key FROM error_projects WHERE id='cli-project'").Scan(&rotated); err != nil {
			return err
		}
		got, err := keys.Open("error_projects", "user_hash_key", "cli-project", rotated)
		if err != nil || !bytes.Equal(got, hashKey) {
			t.Fatal("rotated hash key could not be opened")
		}
		return q.QueryRowContext(ctx, "SELECT actor,target_id,meta FROM audit_log WHERE action='key.reencrypt'").Scan(&actor, &target, &meta)
	}); err != nil {
		t.Fatal(err)
	}
	var m struct {
		KID  string `json:"kid"`
		Rows int64  `json:"rows"`
	}
	if err := json.Unmarshal([]byte(meta), &m); err != nil || actor != "cli" || target != keys.ActiveID() ||
		m.KID != keys.ActiveID() || m.Rows < 1 {
		t.Fatalf("key.reencrypt audit: actor=%q target=%q meta=%s (%v)", actor, target, meta, err)
	}
	// A repeated run is a no-op: the envelopes stay byte for byte and no second audit row appears.
	snapshot := func() (envelope string, audits int) {
		t.Helper()
		if err := db.Inspect(t.Context(), path, func(ctx context.Context, q db.Querier) error {
			return q.QueryRowContext(ctx, `SELECT (SELECT config FROM notification_channels WHERE id = 'cli-ch'),
				(SELECT count(*) FROM audit_log WHERE action = 'key.reencrypt')`).Scan(&envelope, &audits)
		}); err != nil {
			t.Fatal(err)
		}
		return envelope, audits
	}
	envelope, audits := snapshot()
	if out := run("reencrypt", 0); out != "Reencrypted 0 rows\n" {
		t.Fatalf("repeated reencrypt: %q", out)
	}
	if again, n := snapshot(); again != envelope || n != audits || audits != 1 {
		t.Fatalf("repeated reencrypt changed state: envelope same=%v audits %d -> %d", again == envelope, audits, n)
	}
}

func TestBackupCreateCannotStageExport(t *testing.T) {
	fixture := new(capture)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture), apptest.WithEnv(map[string]string{"WATCHET_MIN_FREE_MB": "0"}))
	dest := filepath.Join(t.TempDir(), "missing", "output.tar.gz")
	args := []string{"backup", "create", "--out", dest, "--dir", fixture.a.Config.DataDir}
	var stderr bytes.Buffer
	if got := cli.Run(t.Context(), args, func(string) (string, bool) { return "", false }, strings.NewReader(""), io.Discard, &stderr); got != 1 {
		t.Fatalf("export with missing parent exited %d: %s", got, &stderr)
	}
	if rows := h.Read(t, "SELECT id FROM audit_log WHERE action='selfbackup.create'"); len(rows) != 0 {
		t.Fatal("backup was audited before the export could be staged")
	}
	items, err := fixture.a.SelfBackup.List()
	if err != nil || len(items) != 0 {
		t.Fatalf("archive published after failed staging: %v, %v", items, err)
	}
}

func TestS0_SETUP_2_S0_SETUP_3_CreateAdmin(t *testing.T) {
	fixture := new(capture)
	h := apptest.New(t, apptest.WithModules(fixture))
	run := func(input string, want int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		args = append(args, "--dir", fixture.a.Config.DataDir)
		if got := cli.Run(t.Context(), args, func(string) (string, bool) { return "", false }, strings.NewReader(input), &out, &errOut); got != want {
			t.Fatalf("exit %d, want %d: %s", got, want, errOut.String())
		}
		return out.String() + errOut.String()
	}
	const password = "created admin password"
	run("", 2, "user", "create-admin", "owner@test.local")
	run("", 2, "user", "create-admin", "owner@test.local", "--name", "Owner", password)
	run(password+"\n", 1, "user", "create-admin", "not an email", "--name", "Owner", "--password-stdin")
	run("short\n", 1, "user", "create-admin", "owner@test.local", "--name", "Owner", "--password-stdin")
	if rows := h.Read(t, "SELECT id FROM users"); len(rows) != 0 {
		t.Fatal("a refused create-admin wrote a user")
	}
	if out := run(password+"\n", 0, "user", "create-admin", "Owner@Test.Local", "--name", " Owner ", "--password-stdin"); out != "Admin created\n" {
		t.Fatalf("output %q", out)
	}
	admin := h.Login("owner@test.local", password)
	var me struct {
		User struct {
			Name, Lang, TZ string
			IsAdmin        bool `json:"is_admin"`
		}
	}
	admin.Do("GET", "/api/watchet/me", nil).Decode(&me)
	if !me.User.IsAdmin || me.User.Name != "Owner" || me.User.Lang != "en" || me.User.TZ != "UTC" {
		t.Fatalf("created user = %+v", me.User)
	}
	if out := run(password+"\n", 1, "user", "create-admin", "owner@test.local", "--name", "Again", "--password-stdin"); !strings.Contains(out, "user already exists") {
		t.Fatalf("duplicate output %q", out)
	}
	generated := strings.TrimSpace(run("", 0, "user", "create-admin", "second@test.local", "--name", "Second"))
	if len(generated) != 20 {
		t.Fatalf("generated password length %d", len(generated))
	}
	h.Login("second@test.local", generated)
	rows := h.Read(t, "SELECT actor, meta FROM audit_log WHERE action = 'user.create_admin'")
	if len(rows) != 2 || rows[0]["actor"] != "cli" || !strings.Contains(rows[0]["meta"].(string), "owner@test.local") {
		t.Fatalf("audit rows = %v", rows)
	}
}

func TestS6_ADM_5_CLIDisableNotifiesOwnedWorkspaces(t *testing.T) {
	fixture := new(capture)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture))
	s := h.Seed()
	h.Exec(t, "UPDATE workspace_members SET role = 'owner', permissions = '[]' WHERE user_id = (SELECT id FROM users WHERE email = 'dev@test.local')")
	h.Exec(t, "INSERT INTO workspace_members (workspace_id, user_id, role, created, updated) SELECT ?, id, 'owner', created, created FROM users WHERE email = 'dev@test.local'", s.W2.ID)
	h.Exec(t, "INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated) VALUES ('channel', ?, 'Ops', 'webhook', '{}', 1, 1)", s.W.ID)
	var errOut bytes.Buffer
	args := []string{"user", "disable", "dev@test.local", "--dir", fixture.a.Config.DataDir}
	if got := cli.Run(t.Context(), args, func(string) (string, bool) { return "", false }, strings.NewReader(""), new(bytes.Buffer), &errOut); got != 0 {
		t.Fatalf("exit %d: %s", got, errOut.String())
	}
	for _, ws := range []string{s.W.ID, s.W2.ID} {
		rows := h.Read(t, "SELECT last_reason AS reason FROM incidents WHERE kind = 'workspace_owner_changed' AND point = 1 AND workspace_id = ?", ws)
		if len(rows) != 1 || !strings.Contains(rows[0]["reason"].(string), "command line") {
			t.Fatalf("owner changed notices in %s = %v", ws, rows)
		}
	}
	// The notice is queued in the outbox like the API's; the hub's sender delivers it on its next poll.
	if rows := h.Read(t, "SELECT id FROM notifications_log WHERE channel_id = 'channel' AND event = 'point'"); len(rows) != 1 {
		t.Fatalf("queued deliveries = %v", rows)
	}
}

func TestS6_ADM_5_CLIRepeatedDisableChangesNothing(t *testing.T) {
	fixture := new(capture)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture))
	s := h.Seed()
	h.Exec(t, "UPDATE workspace_members SET role = 'owner', permissions = '[]' WHERE user_id = (SELECT id FROM users WHERE email = 'dev@test.local')")
	args := []string{"user", "disable", "dev@test.local", "--dir", fixture.a.Config.DataDir}
	var out bytes.Buffer
	for range 2 {
		var errOut bytes.Buffer
		out.Reset()
		if got := cli.Run(t.Context(), args, func(string) (string, bool) { return "", false }, strings.NewReader(""), &out, &errOut); got != 0 {
			t.Fatalf("exit %d: %s", got, errOut.String())
		}
	}
	if out.String() != "User already disabled\n" {
		t.Fatalf("second disable printed %q", out.String())
	}
	if rows := h.Read(t, "SELECT id FROM incidents WHERE kind = 'workspace_owner_changed' AND workspace_id = ?", s.W.ID); len(rows) != 1 {
		t.Fatalf("owner changed notices = %d", len(rows))
	}
	if rows := h.Read(t, "SELECT id FROM audit_log WHERE action = 'user.disable'"); len(rows) != 1 {
		t.Fatalf("disable audit rows = %d", len(rows))
	}
}
