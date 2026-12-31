package setup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestS5_SET_18_SetupStopsBeforeANewPassword(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const id = "01J00000000000000000000000"
		_, _ = fmt.Fprintf(w, `{"server_id":%q,"repo_url":%q}`, id, "https://"+r.Host+"/api/watchet/restic/"+id+"/")
	}))
	defer server.Close()
	etc := t.TempDir()
	for name, data := range map[string]string{
		"restic":    "",
		"agent.env": "WATCHET_HUB_URL=" + server.URL + "\nWATCHET_AGENT_TOKEN=wta_" + strings.Repeat("x", 43) + "\n",
	} {
		if err := os.WriteFile(filepath.Join(etc, name), []byte(data), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	o := Options{
		Options: backup.Options{Restic: filepath.Join(etc, "restic"), Etc: etc, Cache: t.TempDir(), Self: "/fixture/watchet-agent"},
		Etc:     etc, UID: 1000, TestMode: true, Out: &out, Docker: &setupDocker{adminOK: true, version: "160004"},
		Now:        func() time.Time { return time.Unix(1234, 0) },
		HTTPClient: func(string) (*http.Client, error) { return server.Client(), nil },
		RunLocal: func(_ context.Context, command backup.LocalCommand) (int, error) {
			if args := strings.Join(command.Argv, " "); !strings.HasSuffix(args, "cat config") {
				t.Errorf("setup went on with %q", args)
			}
			return 12, nil
		},
	}
	if code := Run(t.Context(), []string{"setup", "--yes"}, strings.NewReader(""), o); code != 1 || !strings.Contains(out.String(), "--repo-password-file") {
		t.Fatalf("setup exit %d: %s", code, out.String())
	}
	for _, name := range []string{"secrets/restic.pw", "databases.yaml"} {
		if _, err := os.Stat(filepath.Join(etc, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("setup wrote %s", name)
		}
	}
}
