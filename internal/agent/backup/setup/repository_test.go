package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

func TestS5_SET_18_ReinstalledServerNeedsTheOldPassword(t *testing.T) {
	for name, tt := range map[string]struct {
		code int
		want error
	}{
		"another password": {12, errOldRepository}, "the probe opens it": {0, errOldRepository}, "no repository": {10, nil},
	} {
		t.Run(name, func(t *testing.T) {
			etc := t.TempDir()
			o := Options{Etc: etc, Options: backup.Options{Etc: etc, Restic: "/fixture/restic"}}
			o.RunLocal = func(_ context.Context, command backup.LocalCommand) (int, error) {
				if !strings.HasSuffix(strings.Join(command.Argv, " "), "cat config") {
					t.Errorf("command %q changes the repository", command.Argv)
				}
				if slices.ContainsFunc(command.Env, func(v string) bool { return strings.HasPrefix(v, "RESTIC_PASSWORD_FILE=") }) {
					t.Error("the probe reads a password file that is not there")
				}
				return tt.code, nil
			}
			if err := o.refuseOldRepository(t.Context(), identity{ServerID: "server", RepoURL: "https://hub.example/"}); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if _, err := os.Stat(filepath.Join(etc, "secrets", "restic.pw")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("a password was written")
			}
		})
	}
}
