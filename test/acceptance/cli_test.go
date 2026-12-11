//go:build itest

package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/test/hubtest"
)

func TestS0_A12_S0_CLI_1_S0_CLI_4_S0_DB_13_CLI(t *testing.T) {
	h, admin := running(t)
	w := createWorkspace(h, admin, "cli-workspace")
	dev := inviteDeveloper(h, admin, w)
	const email = "developer@acceptance.test"
	const fresh = "replacement via stdin"
	cli(t, h, "", 0, "watchet ", "version")
	cli(t, h, "", 2, "usage:", "version", "extra")
	cli(t, h, "", 0, "", "healthcheck")
	cli(t, h, "", 0, email, "user", "list")
	cli(t, h, "", 2, "usage:", "user", "list", "extra")
	cli(t, h, "", 2, "usage:", "user", "reset-password")
	for _, action := range []string{"make-admin", "disable", "reset-password"} {
		cli(t, h, "", 1, "user not found", "user", action, "missing@acceptance.test")
	}
	cli(t, h, "", 1, "last enabled administrator", "user", "disable", hubtest.Email)
	duringWriteLoad(t, h, admin, func() {
		cli(t, h, fresh+"\n", 0, "User updated", "user", "reset-password", email, "--password-stdin")
	})
	h.Do(dev, "GET", api+"/me", nil).Want(t, 401, "unauthenticated")
	h.Login(dev, email, fresh).Want(t, 200, "")
	generated := strings.TrimSpace(cli(t, h, "", 0, "", "user", "reset-password", email))
	if len(generated) != 20 {
		t.Fatal("unexpected generated password length")
	}
	h.Login(dev, email, generated).Want(t, 200, "")
	cli(t, h, "", 0, "User updated", "user", "make-admin", email)
	cli(t, h, "", 0, "User updated", "user", "disable", email)
	h.Do(dev, "GET", api+"/me", nil).Want(t, 401, "unauthenticated")
	h.Login(dev, email, generated).Want(t, 400, "invalid_credentials")

	out := filepath.Join(t.TempDir(), "cli.tar.gz")
	name := strings.TrimSpace(cli(t, h, "", 0, "watchet-", "backup", "create", "--out", out))
	cli(t, h, "", 0, name, "backup", "list")
	cli(t, h, "", 2, "usage:", "backup", "list", "extra")
	cli(t, h, "", 2, "usage:", "backup", "create")
	cli(t, h, "", 1, "output already exists", "backup", "download", name, "--out", out)
	cli(t, h, "", 1, "another Watchet", "backup", "restore", out)
	readArchive(t, out, keyCanaries(t, mustRead(t, filepath.Join(h.Dir, "encryption.key")))...)
	cli(t, h, "", 0, "settings.key_check", "key", "status")
	cli(t, h, "", 2, "usage:", "key", "generate", "extra")
	cli(t, h, "", 2, "usage:", "key", "status", "extra")
	cli(t, h, "", 1, "another Watchet", "key", "reencrypt")
	h.Stop()
	cli(t, h, "", 1, "", "healthcheck")
}

func duringWriteLoad(t *testing.T, h *hubtest.Hub, admin *http.Client, work func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		for n := 0; ctx.Err() == nil; n++ {
			slug := fmt.Sprintf("cli-load-%d", n)
			r, err := h.Request(ctx, admin, "POST", api+"/workspaces", map[string]string{"name": slug, "slug": slug})
			if ctx.Err() != nil {
				break
			}
			if err != nil || r.Status != 201 {
				done <- fmt.Errorf("API write load: HTTP %d: %w", r.Status, err)
				return
			}
			if n == 0 {
				close(started)
			}
		}
		done <- nil
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	}
	work()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
