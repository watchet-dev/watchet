//go:build dbtest

package dbtest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/test/backup/backupstest"
)

type databaseFixture struct {
	t       *testing.T
	ctx     context.Context
	network string
}

func newDatabaseFixture(t *testing.T) databaseFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	t.Cleanup(cancel)
	network := "watchet-it-db-" + strings.ToLower(rand.Text())
	f := databaseFixture{t: t, ctx: ctx, network: network}
	f.docker(nil, nil, "network", "create", "--label", "watchet-it=1", network)
	t.Cleanup(func() { f.cleanup("network", "rm", network) })
	return f
}

func (f databaseFixture) command(input []byte, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(f.ctx, "docker", args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = bytes.NewReader(input)
	return cmd.Output()
}

func (f databaseFixture) docker(input []byte, env []string, args ...string) []byte {
	f.t.Helper()
	out, err := f.command(input, env, args...)
	if err != nil {
		var stderr []byte
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			stderr = exit.Stderr
		}
		f.t.Fatalf("disposable fixture: docker %s failed: %v\nstdout: %s\nstderr: %s", strings.Join(args, " "), err, out, stderr)
	}
	return out
}

func (f databaseFixture) cleanup(args ...string) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(f.ctx), 30*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "docker", args...).Run(); err != nil {
		f.t.Errorf("disposable fixture cleanup: %v", err)
	}
}

func (f databaseFixture) start(image string, env []string, cmd ...string) string {
	f.t.Helper()
	name := "watchet-it-db-" + strings.ToLower(rand.Text())
	args := []string{"run", "-d", "--rm", "--name", name, "--label", "watchet-it=1", "--network", f.network}
	for _, setting := range env {
		key, _, _ := strings.Cut(setting, "=")
		args = append(args, "--env", key)
	}
	f.docker(nil, env, append(append(args, image), cmd...)...)
	f.t.Cleanup(func() { f.cleanup("stop", "-t", "2", name) })
	return name
}

func (f databaseFixture) ready(name string, args ...string) {
	f.t.Helper()
	backupstest.Poll(f.t, 90*time.Second, "disposable database did not become ready", func() bool {
		_, err := f.command(nil, nil, append([]string{"exec", name}, args...)...)
		return err == nil
	})
}

// dockerSocket exposes discovery and command execution only for the fixture's named container.
func (f databaseFixture) dockerSocket(name string) string {
	f.t.Helper()
	for _, socket := range []string{"/var/run/postgresql/.s.PGSQL.5432", "/var/run/mysqld/mysqld.sock"} {
		if _, err := os.Lstat(socket); !os.IsNotExist(err) {
			f.t.Fatal("host discovery is unsafe while a standard database socket exists")
		}
	}
	socket := filepath.Join(f.t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		f.t.Fatal(err)
	}
	var ids sync.Map
	path := os.Getenv("DOCKER_HOST")
	if path == "" {
		path = "unix:///var/run/docker.sock"
	}
	dockerPath, unix := strings.CutPrefix(path, "unix://")
	if !unix {
		f.t.Fatal("database fixture requires a local Unix Docker socket")
	}
	dialer := net.Dialer{}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", dockerPath)
	}}
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = "http", "docker"
			if r.Out.URL.Path == "/containers/json" {
				q := r.Out.URL.Query()
				q.Set("filters", fmt.Sprintf(`{"network":[%q],"name":[%q],"label":["watchet-it=1"]}`, f.network, name))
				r.Out.URL.RawQuery = q.Encode()
			}
		},
		ModifyResponse: func(r *http.Response) error {
			if !strings.HasSuffix(r.Request.URL.Path, "/exec") || r.StatusCode != http.StatusCreated {
				return nil
			}
			defer r.Body.Close()
			raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
			if err != nil {
				return err
			}
			var result struct {
				ID string `json:"Id"`
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				return err
			}
			ids.Store(result.ID, true)
			r.Body = io.NopCloser(bytes.NewReader(raw))
			return nil
		},
	}
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /containers/json", "GET /containers/" + name + "/json", "POST /containers/" + name + "/exec":
			proxy.ServeHTTP(w, r)
			return
		}
		if rest, ok := strings.CutPrefix(r.URL.Path, "/exec/"); ok {
			id, step, _ := strings.Cut(rest, "/")
			if _, ours := ids.Load(id); ours && (step == "start" && r.Method == "POST" || step == "json" && r.Method == "GET") {
				proxy.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	})}
	go func() { _ = server.Serve(listener) }()
	f.t.Cleanup(func() { _ = server.Close(); transport.CloseIdleConnections() })
	return socket
}
