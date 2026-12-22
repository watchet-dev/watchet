package account_test

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// storedCodes are the stored hashes of the admin's recovery codes and the user's ID.
func storedCodes(t *testing.T, h *apptest.Hub) (string, [][]byte) {
	t.Helper()
	var hashes [][]byte
	var user string
	for _, row := range h.Read(t, "SELECT user_id, hash FROM totp_recovery_codes ORDER BY hash") {
		user = row["user_id"].(string)
		hashes = append(hashes, row["hash"].([]byte))
	}
	return user, hashes
}

func TestS18_OTP_4_RecoveryCodesNeedTheHubKey(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	_, codes := h.EnableTOTP(h.Login(apptest.AdminEmail, apptest.Password))
	user, stored := storedCodes(t, h)
	// The hash a hub before this version stored: no secret in it, so a copy of the database was enough to search.
	unkeyed := func(code string) []byte {
		sum := sha256.Sum256([]byte("watchet-recovery\x00" + user + "\x00" + strings.ReplaceAll(code, "-", "")))
		return sum[:]
	}
	holds := func(hashes [][]byte, want []byte) bool {
		for _, hash := range hashes {
			if bytes.Equal(hash, want) {
				return true
			}
		}
		return false
	}
	if len(stored) != 10 || holds(stored, unkeyed(codes[0])) {
		t.Fatal("a recovery code is stored without the hub key")
	}

	// Codes from before the upgrade: their hashes get the key at the next start, once, and the codes still work.
	h.Exec(t, "UPDATE settings SET recovery_key = ''")
	h.Exec(t, "DELETE FROM totp_recovery_codes")
	for _, code := range codes {
		h.Exec(t, "INSERT INTO totp_recovery_codes (user_id, hash) VALUES (?, ?)", user, unkeyed(code))
	}
	h.Restart()
	_, upgraded := storedCodes(t, h)
	if len(upgraded) != 10 || holds(upgraded, unkeyed(codes[0])) {
		t.Fatal("an old hash was left without the key")
	}
	h.Restart()
	if _, again := storedCodes(t, h); !bytes.Equal(bytes.Join(again, nil), bytes.Join(upgraded, nil)) {
		t.Fatal("a second start changed the hashes")
	}
	signIn := func(code string) int {
		var challenge struct{ Ticket string }
		c := h.Anon()
		c.Do("POST", root+"auth/login", map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}).Decode(&challenge)
		return c.Do("POST", root+"auth/login/totp", map[string]string{"ticket": challenge.Ticket, "code": code}).Status()
	}
	if got := signIn(codes[3]); got != 200 {
		t.Fatalf("a code from before the upgrade: %d", got)
	}
	if got := signIn(codes[3]); got == 200 {
		t.Fatal("a used code signed in again")
	}
}
