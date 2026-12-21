package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/cli"
)

func TestS18_RST_2_CLIResetsTwoFactor(t *testing.T) {
	fixture := new(capture)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture))
	run := func(want int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		args = append(args, "--dir", fixture.a.Config.DataDir)
		if got := cli.Run(t.Context(), args, func(string) (string, bool) { return "", false }, strings.NewReader(""), &out, &errOut); got != want {
			t.Fatalf("exit %d, want %d: %s", got, want, errOut.String())
		}
		return out.String()
	}
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	h.EnableTOTP(admin)
	if out := run(0, "user", "reset-2fa", apptest.AdminEmail); !strings.Contains(out, "turned off") {
		t.Fatalf("output: %q", out)
	}
	if got := admin.Do("GET", "/api/watchet/me", nil).Status(); got != 401 {
		t.Fatalf("session after the reset: %d", got)
	}
	admin = h.Login(apptest.AdminEmail, apptest.Password)
	if !admin.Do("GET", "/api/watchet/me", nil).Contains(`"totp":false`) {
		t.Fatal("TOTP still on")
	}
	if out := run(0, "user", "reset-2fa", apptest.AdminEmail); !strings.Contains(out, "already off") {
		t.Fatalf("repeat output: %q", out)
	}
	rows := h.Read(t, "SELECT meta FROM audit_log WHERE actor = 'cli' AND action = 'user.reset_2fa'")
	if len(rows) != 1 || rows[0]["meta"] != `{"sessions_revoked":1}` {
		t.Fatalf("CLI audit: %v", rows)
	}
	run(1, "user", "reset-2fa", "missing@test.local")
	run(2, "user", "reset-2fa", apptest.AdminEmail, "--password-stdin")
}
