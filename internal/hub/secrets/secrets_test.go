package secrets

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

var (
	keyA = strings.Repeat("00", 32)
	keyB = strings.Repeat("ab", 32)
)

func TestS0_KEY_1_S0_KEY_12_KeyIDAndFormatting(t *testing.T) {
	ring, err := parse(strings.NewReader("active "+keyA), nil)
	if err != nil || ring.ActiveID() != "43d7c292dfac6765" {
		t.Fatalf("unexpected key ID: %v, %v", ring, err)
	}
	text := fmt.Sprintf("%v %+v %#v %s", ring, ring, ring, ring)
	if strings.Contains(text, keyA) {
		t.Fatal("formatting disclosed key material")
	}
}

func TestS0_KEY_2_EnvironmentWins(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "encryption.key"), []byte("invalid file"), 0o600); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	ring, err := Load(dir, keyA, keyB, "", slog.New(slog.NewTextHandler(&log, nil)))
	if err != nil || len(ring.KIDs()) != 2 || !strings.Contains(log.String(), "ignored") {
		t.Fatalf("environment keyring: %v, %v", ring, err)
	}
	if logText := log.String(); strings.Contains(logText, keyA) || strings.Contains(logText, keyB) {
		t.Fatal("log disclosed key material")
	}
	if _, err := Load(dir, keyA, keyA, "", slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("duplicate environment key accepted")
	}
}

func TestS0_KEY_3_KeyFileFormat(t *testing.T) {
	tests := []struct {
		name, file string
		valid      bool
	}{
		{"valid", "# header\n\nold " + strings.ToUpper(keyB) + "\nactive " + keyA, true},
		{"two active", "active " + keyA + "\nactive " + keyB, false},
		{"bad hex", "active " + strings.Repeat("gz", 32), false},
		{"short", "active ab", false},
		{"duplicate", "active " + keyA + "\nold " + keyA, false},
		{"old only", "old " + keyA, false},
		{"unknown directive", "key " + keyA, false},
		{"sixteen old", "active " + keyA + "\n" + oldKeys(16), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse(strings.NewReader(tc.file), nil)
			if (err == nil) != tc.valid || err != nil && (!strings.Contains(err.Error(), "line ") || strings.Contains(err.Error(), keyA)) {
				t.Fatalf("parse result: %v", err)
			}
		})
	}
}

func oldKeys(n int) string {
	var out strings.Builder
	for i := 1; i <= n; i++ {
		_, _ = fmt.Fprintf(&out, "old %064x\n", i)
	}
	return out.String()
}

func TestS0_KEY_4_KeyFilePermissions(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o640, 0o604} {
		path := filepath.Join(t.TempDir(), "encryption.key")
		if err := os.WriteFile(path, []byte("active "+keyA), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		_, err := loadFile(path)
		if mode == 0o600 && err != nil || mode != 0o600 && (err == nil || !strings.Contains(err.Error(), "chmod 600")) {
			t.Fatalf("mode %o: %v", mode, err)
		}
		link := filepath.Join(t.TempDir(), "encryption.key")
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		if _, err := loadFile(link); err == nil || !strings.Contains(err.Error(), "chmod 600") {
			t.Fatalf("symlink: %v", err)
		}
	}
	if validKeyFile(0o600, uint32(os.Geteuid()+1)) || validKeyFile(os.ModeDir|0o700, uint32(os.Geteuid())) {
		t.Fatal("foreign owner or nonregular file accepted")
	}
}

func TestS0_KEY_5_Generation(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	if _, err := Load(dir, "", "", "v1:0123456789abcdef:AA", log); err == nil || !strings.Contains(err.Error(), "encryption key missing (key id 0123456789abcdef)") {
		t.Fatalf("missing key file with existing key check: %v", err)
	}
	start := make(chan struct{})
	ids := make(chan string, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			<-start
			ring, err := Load(dir, "", "", "", log)
			if err != nil {
				t.Error(err)
				return
			}
			ids <- ring.ActiveID()
		})
	}
	close(start)
	wg.Wait()
	close(ids)
	first, second := <-ids, <-ids
	if first == "" || first != second {
		t.Fatal("concurrent generation did not converge")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "encryption.key" {
		t.Fatalf("unexpected directory entries: %v, %v", entries, err)
	}
}

func TestS0_KEY_6_S0_KEY_7_S0_KEY_8_Envelope(t *testing.T) {
	ring, err := parse(strings.NewReader("active "+keyA), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range [][2]string{{"settings", "other"}, {"other", "key_check"}} {
		if err := ring.RegisterField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := ring.RegisterField("settings", "key_check"); err == nil {
		t.Fatal("duplicate field accepted")
	}
	ring.Freeze()
	if err := ring.RegisterField("late", "field"); err == nil {
		t.Fatal("late field accepted")
	}
	plain := []byte("fixture")
	sealed, err := ring.Seal("settings", "key_check", "global", plain)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ring.Seal("settings", "key_check", "global", plain)
	if err != nil || second == sealed {
		t.Fatal("seals reused a nonce")
	}
	got, err := ring.Open("settings", "key_check", "global", sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatal("round trip failed")
	}
	for _, input := range [][4]string{
		{"settings", "key_check", "other", sealed},
		{"settings", "other", "global", sealed},
		{"other", "key_check", "global", sealed},
		{"unregistered", "key_check", "global", sealed},
		{"settings", "key_check", "global", "v2" + sealed[2:]},
		{"settings", "key_check", "global", "v1:0123456789abcdef:" + strings.Split(sealed, ":")[2]},
		{"settings", "key_check", "global", sealed + "!"},
		{"settings", "key_check", "global", sealed[:20]},
		{"settings", "key_check", "global", sealed[:20] + "AA"},
		{"settings", "key_check", "global", flipEnvelope(sealed)},
	} {
		got, err := ring.Open(input[0], input[1], input[2], input[3])
		if err == nil || got != nil {
			t.Fatal("invalid envelope accepted")
		}
	}
	if _, err := ring.Seal("settings", "key_check", "global", make([]byte, 65537)); err == nil {
		t.Fatal("oversize plaintext accepted")
	}
	if _, err := ring.Seal("unregistered", "key_check", "global", nil); err == nil {
		t.Fatal("unregistered field accepted")
	}
}

func flipEnvelope(s string) string {
	pos := 20
	if s[pos] == 'A' {
		return s[:pos] + "B" + s[pos+1:]
	}
	return s[:pos] + "A" + s[pos+1:]
}

func TestS0_KEY_9_KeyCheckRotation(t *testing.T) {
	// Every migration runs first: under -race on a loaded CI runner they took longer than 5 s.
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	dir := t.TempDir()
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: clock.NewFake(time.Unix(0, 0))})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	original, err := Load(dir, keyA, "", "", log)
	if err != nil {
		t.Fatal(err)
	}
	if err := original.Check(ctx, d); err != nil {
		t.Fatal(err)
	}
	wrong, err := Load(dir, keyB, "", "", log)
	if err != nil {
		t.Fatal(err)
	}
	if err := wrong.Check(ctx, d); err == nil || !strings.Contains(err.Error(), original.ActiveID()) {
		t.Fatalf("wrong key: %v", err)
	}
	rotated, err := Load(dir, keyB, keyA, "", log)
	if err != nil {
		t.Fatal(err)
	}
	if err := rotated.Check(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := wrong.Check(ctx, d); err != nil {
		t.Fatalf("resealed check requires old key: %v", err)
	}
	value, err := settings.Get(ctx, d.Reader())
	if err != nil || !strings.HasPrefix(value.KeyCheck, "v1:"+wrong.ActiveID()+":") {
		t.Fatal("key check was not resealed")
	}
	missing := strings.Repeat("1", 16)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), "INSERT INTO users (id,email,name,password_hash,created,updated) VALUES ('fixture','fixture@example.test','Fixture',?,0,0)", "$argon2id$fixture")
		if err != nil {
			return err
		}
		if err := wrong.RegisterField("users", "name"); err != nil {
			return err
		}
		_, err = tx.ExecContext(tx.Context(), "UPDATE users SET name = ?", "v1:"+missing+":AA")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := wrong.Check(ctx, d); err == nil || !strings.Contains(err.Error(), "users.name: "+missing+" (1 rows)") {
		t.Fatalf("missing key report: %v", err)
	}
}

func TestS0_KEY_11_ReencryptIntegerIDs(t *testing.T) {
	// Every migration runs first: under -race on a loaded CI runner they took longer than 10 s.
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	dir := t.TempDir()
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: clock.NewFake(time.Unix(0, 0))})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	if _, err := d.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	old, err := Load(dir, keyA, "", "", log)
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := Load(dir, keyB, keyA, "", log)
	if err != nil {
		t.Fatal(err)
	}
	for _, ring := range []*Keyring{old, rotated} {
		if err := ring.RegisterField("numbered", "secret"); err != nil {
			t.Fatal(err)
		}
	}
	// A field whose table or column is absent, as in a backup from an older schema, is skipped.
	if err := rotated.RegisterField("absent", "secret"); err != nil {
		t.Fatal(err)
	}
	if err := rotated.RegisterField("numbered", "later"); err != nil {
		t.Fatal(err)
	}
	const n = 600 // more than one 500-row page
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(tx.Context(), "CREATE TABLE numbered (id INTEGER PRIMARY KEY, secret TEXT NOT NULL DEFAULT '') STRICT"); err != nil {
			return err
		}
		for id := 1; id <= n; id++ {
			sealed, err := old.Seal("numbered", "secret", strconv.Itoa(id), []byte("fixture"))
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(tx.Context(), "INSERT INTO numbered VALUES (?,?)", id, sealed); err != nil {
				return err
			}
		}
		_, err := rotated.Reencrypt(tx.Context(), tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var resealed int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM numbered WHERE secret LIKE ?", "v1:"+rotated.ActiveID()+":%").Scan(&resealed); err != nil || resealed != n {
		t.Fatalf("resealed %d of %d integer-id rows: %v", resealed, n, err)
	}
	got, err := rotated.Open("numbered", "secret", strconv.Itoa(n), mustSecret(t, d, n))
	if err != nil || string(got) != "fixture" {
		t.Fatalf("resealed value does not open: %v", err)
	}
	used, err := rotated.UsedKeys(ctx, d.Reader())
	if err != nil || len(used) != 1 || used[0].Table != "numbered" || used[0].Rows != n {
		t.Fatalf("used keys = %+v, %v", used, err)
	}
}

func mustSecret(t *testing.T, d *db.DB, id int) string {
	t.Helper()
	var secret string
	if err := d.Reader().QueryRowContext(t.Context(), "SELECT secret FROM numbered WHERE id=?", id).Scan(&secret); err != nil {
		t.Fatal(err)
	}
	return secret
}

func TestS0_KEY_10_Mask(t *testing.T) {
	for input, want := range map[string]string{"": "••••", "abcdefghijk": "••••", "abcdefghijkl": "••••ijkl", "あいうえおかきくけこさし": "••••けこさし"} {
		if got := Mask(input); got != want {
			t.Errorf("Mask = %q, want %q", got, want)
		}
	}
}

func FuzzEnvelopeOpen(f *testing.F) {
	ring, err := parse(strings.NewReader("active "+keyA), nil)
	if err != nil {
		f.Fatal(err)
	}
	nonce := make([]byte, nonceSize)
	payload := ring.keys[ring.ActiveID()].Seal(nonce, nonce, []byte("fixture"), associatedData("settings", "key_check", "global"))
	sealed := "v1:" + ring.ActiveID() + ":" + rawURL.EncodeToString(payload)
	f.Add(sealed, "global")
	f.Add(flipEnvelope(sealed), "global")
	f.Add(sealed, "wrong")
	f.Fuzz(func(t *testing.T, envelope, row string) {
		got, err := ring.Open("settings", "key_check", row, envelope)
		if envelope == sealed && row == "global" {
			if err != nil || string(got) != "fixture" {
				t.Fatal("valid envelope rejected")
			}
		} else if err == nil || got != nil {
			t.Fatal("changed envelope accepted")
		}
	})
}

func FuzzKeyringParse(f *testing.F) {
	f.Add("active " + keyA)
	f.Add("active invalid")
	f.Fuzz(func(t *testing.T, input string) {
		ring, err := parse(strings.NewReader(input), nil)
		if err != nil {
			if !strings.HasPrefix(err.Error(), "line ") || ring != nil {
				t.Fatal("invalid parse error")
			}
			return
		}
		if id, err := hex.DecodeString(ring.ActiveID()); err != nil || len(id) != 8 {
			t.Fatal("invalid active key ID")
		}
	})
}
