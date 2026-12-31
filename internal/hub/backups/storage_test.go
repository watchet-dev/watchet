package backups_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/installer"
)

type storageModule struct {
	dir     string
	storage *backups.Storage
}

func (*storageModule) Name() string { return "backups" }
func (m *storageModule) Register(a *app.App, router *httpx.Router) error {
	m.storage = backups.NewStorage(m.dir, a.DB, a.Clock, a.Gateway)
	return m.storage.Register(router, a.Access)
}
func (m *storageModule) Start(ctx context.Context) error { return m.storage.Start(ctx) }
func (m *storageModule) Stop(ctx context.Context) error  { return m.storage.Stop(ctx) }

type storageFixture struct {
	hub                 *apptest.Hub
	seed                apptest.Seed
	root, server, token string
	client              *http.Client
}

// allPermissions grants the fixture admin every workspace permission key.
const allPermissions = `["members.remove","members.manage","invites.manage","servers.manage","servers.commands",` +
	`"sites.manage","heartbeats.manage","groups.manage","maintenance.manage","status.manage","errors.projects",` +
	`"errors.triage","alerts.manage","backups.manage","backups.restore"]`

func newStorageFixture(t *testing.T) storageFixture {
	t.Helper()
	dir := t.TempDir()
	module := &storageModule{dir: dir}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(module))
	return enrollStorageFixture(t, h, dir)
}

func enrollStorageFixture(t *testing.T, h *apptest.Hub, dir string) storageFixture {
	t.Helper()
	actors := h.Seed()
	for _, ws := range []string{actors.W.ID, actors.W2.ID} {
		h.Exec(t, `INSERT INTO workspace_members(workspace_id,user_id,role,permissions,created,updated)
SELECT ?,id,'developer',?,1,1 FROM users WHERE email=?`, ws, allPermissions, apptest.AdminEmail)
	}
	server, token := h.Enroll(t, "matrix-w")
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = h.HTTPClient().Transport.(*http.Transport).TLSClientConfig.Clone()
	t.Cleanup(transport.CloseIdleConnections)
	return storageFixture{hub: h, seed: actors, root: dir, server: server, token: token, client: &http.Client{Transport: transport, Timeout: 30 * time.Second}}
}

func (f storageFixture) url() string { return f.hub.URL() + "/api/watchet/restic/" + f.server + "/" }

func (f storageFixture) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, f.url()+path, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(f.server, f.token)
	return req, nil
}

func (f storageFixture) do(t *testing.T, method, path string, body io.Reader, want int, headers ...string) ([]byte, http.Header) {
	t.Helper()
	req, err := f.request(t.Context(), method, path, body)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		t.Fatalf("%s %s = %d %s, %v, want %d", method, path, res.StatusCode, data, err, want)
	}
	return data, res.Header
}

func nameOf(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

func TestS5_AUTH_1_S5_AUTH_2_StorageCredentials(t *testing.T) {
	f := newStorageFixture(t)
	other, otherToken := f.hub.Enroll(t, "matrix-w2")
	for _, tc := range []struct {
		name string
		auth func(*http.Request)
		want int
	}{
		{"none", func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{"bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+f.token) }, 401},
		{"wrong password", func(r *http.Request) { r.SetBasicAuth(f.server, "fixture incorrect") }, 401},
		{"other agent", func(r *http.Request) { r.SetBasicAuth(other, otherToken) }, 403},
		{"agent", func(*http.Request) {}, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := f.request(t.Context(), "GET", "keys/", nil)
			if err != nil {
				t.Fatal(err)
			}
			tc.auth(req)
			res, err := f.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", res.StatusCode, tc.want)
			}
			if tc.want == 401 && res.Header.Get("WWW-Authenticate") != `Basic realm="watchet"` {
				t.Fatal("missing Basic challenge")
			}
		})
	}
}

func TestS5_AUTH_3_FourRequestsPerCredential(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	defer func() { f.client.CloseIdleConnections() }()
	for i := range 4 {
		reader, writer := io.Pipe()
		t.Cleanup(func() { _ = writer.Close() })
		req, err := f.request(t.Context(), "POST", "keys/"+nameOf(string(rune('a'+i))), reader)
		if err != nil {
			t.Fatal(err)
		}
		req.ContentLength = 2
		go func() {
			if res, err := f.client.Do(req); err == nil {
				_ = res.Body.Close()
			}
		}()
		if _, err := writer.Write([]byte{'a'}); err != nil {
			t.Fatal(err)
		}
	}
	tmp := filepath.Join(f.root, "restic", f.server, ".tmp")
	deadline := time.Now().Add(2 * time.Second)
	for {
		items, err := os.ReadDir(tmp)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) == 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("in-flight uploads: %d", len(items))
		}
		time.Sleep(time.Millisecond)
	}
	_, headers := f.do(t, "GET", "keys/", nil, 429)
	if headers.Get("Retry-After") != "1" {
		t.Fatalf("Retry-After: %s", headers.Get("Retry-After"))
	}
}

func TestS5_AUTH_3_SlowReadsOfAWorkspace(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	other := f
	other.server, other.token = f.hub.Enroll(t, "matrix-w2")
	other.do(t, "POST", "?create=true", nil, 200)
	// Larger than what the connection buffers take, so that an answer nobody reads stays open.
	large := nameOf("large")
	path := filepath.Join(f.root, "restic", f.server, "data", large[:2], large)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 64<<20); err != nil {
		t.Fatal(err)
	}
	var open []io.Closer
	for range 3 {
		header := readTokenHeader(seedReadToken(t, f, true, nil))
		for range 4 {
			req, err := f.request(t.Context(), "GET", "data/"+large, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", header)
			res, err := f.client.Do(req)
			if err != nil || res.StatusCode != 200 {
				t.Fatalf("read %d: %v, %v", len(open), res, err)
			}
			open = append(open, res.Body)
		}
	}
	reader := []string{"Authorization", readTokenHeader(seedReadToken(t, f, true, nil))}
	if _, headers := f.do(t, "GET", "keys/", nil, 429, reader...); headers.Get("Retry-After") != "1" {
		t.Fatalf("Retry-After: %s", headers.Get("Retry-After"))
	}
	f.do(t, "HEAD", "data/"+large, nil, 200, reader...)
	other.do(t, "GET", "keys/", nil, 200)
	// The backup of the server goes on beside the restores.
	f.do(t, "GET", "keys/", nil, 200)
	f.do(t, "POST", "keys/"+nameOf("key"), strings.NewReader("key"), 200)
	for _, body := range open {
		_ = body.Close()
	}
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		req, err := f.request(t.Context(), "GET", "keys/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(reader[0], reader[1])
		res, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after the slow reads ended: %d", res.StatusCode)
		}
	}
}

func TestS5_RST_1_S5_RST_2_S5_REPO_1_RepositoryCreation(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "", nil, 400)
	f.do(t, "GET", "wrong/", nil, 404)
	for range 2 {
		f.do(t, "POST", "?create=true", nil, 200)
	}
	repo := filepath.Join(f.root, "restic", f.server)
	for _, path := range []string{".", "keys", "locks", "snapshots", "index", "data", "data/00", "data/ff", ".tmp"} {
		info, err := os.Stat(filepath.Join(repo, path))
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Fatalf("directory %s: %v, %v", path, info, err)
		}
	}
	children, err := os.ReadDir(filepath.Join(repo, "data"))
	if err != nil || len(children) != 256 {
		t.Fatalf("data directories = %d, %v", len(children), err)
	}
	rows := f.hub.Read(t, "SELECT server_id,location,server_name FROM backup_repos WHERE server_id=?", f.server)
	if len(rows) != 1 || rows[0]["location"] != "restic/"+f.server || rows[0]["server_name"] != "Test agent" {
		t.Fatalf("repository rows = %v", rows)
	}
}

func TestS5_RST_3_S5_RST_4_S5_RST_5_S5_RST_6_S5_RST_7_S5_RST_8_S5_POL_1_StorageOperations(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "HEAD", "config", nil, 404)
	f.do(t, "DELETE", "config", nil, 403)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	f.do(t, "POST", "config", strings.NewReader("alternate"), 403)
	f.do(t, "DELETE", "config", nil, 403, "Authorization", readTokenHeader(seedReadToken(t, f, false, nil)))
	raw, headers := f.do(t, "GET", "config", nil, 200)
	if string(raw) != "config" || headers.Get("Content-Length") != "6" {
		t.Fatalf("config = %q, %v", raw, headers)
	}
	f.do(t, "DELETE", "keys/"+nameOf("missing"), nil, 403)
	f.do(t, "POST", "data/not-a-hash", strings.NewReader("test"), 400)
	f.do(t, "POST", "data/"+nameOf("test"), strings.NewReader("bad hash"), 400)
	name := nameOf("sample")
	f.do(t, "POST", "data/"+name, strings.NewReader("sample"), 200)
	f.do(t, "POST", "data/"+name, strings.NewReader("sample"), 200)
	f.do(t, "POST", "data/"+name, strings.NewReader("bad hash"), 400)
	another := nameOf("another pack")
	f.do(t, "POST", "data/"+another, strings.NewReader("another pack"), 200)
	raw, headers = f.do(t, "GET", "data/", nil, 200)
	var names []string
	if json.Unmarshal(raw, &names) != nil || len(names) != 2 || headers.Get("Content-Type") != "application/json" {
		t.Fatalf("v1 list = %s", raw)
	}
	raw, headers = f.do(t, "GET", "data/", nil, 200, "Accept", "application/vnd.x.restic.rest.v2")
	var packs []struct {
		Name string
		Size int
	}
	if json.Unmarshal(raw, &packs) != nil || len(packs) != 2 || headers.Get("Content-Type") != "application/vnd.x.restic.rest.v2" {
		t.Fatalf("v2 list = %s", raw)
	}
	raw, _ = f.do(t, "GET", "data/"+name, nil, 206, "Range", "bytes=1-2")
	if string(raw) != "am" {
		t.Fatalf("range = %q", raw)
	}
	raw, _ = f.do(t, "GET", "data/"+name, nil, 416, "Range", "bytes=8-")
	if !json.Valid(raw) {
		t.Fatalf("range error = %q", raw)
	}
	f.do(t, "DELETE", "data/"+nameOf("missing"), nil, 200)
	lock := nameOf("lock")
	f.do(t, "POST", "locks/"+lock, strings.NewReader("lock"), 200)
	f.do(t, "DELETE", "locks/"+lock, nil, 200)
	f.do(t, "DELETE", "locks/"+lock, nil, 200)
	info, err := os.Stat(filepath.Join(f.root, "restic", f.server, "data", name[:2], name))
	if err != nil || !info.ModTime().Equal(f.hub.Clock().Now()) || info.Mode().Perm() != 0o600 {
		t.Fatalf("receipt metadata = %v, %v", info, err)
	}
	rows := f.hub.Read(t, "SELECT initialized_ms FROM backup_repos WHERE server_id=?", f.server)
	if len(rows) != 1 || rows[0]["initialized_ms"] != f.hub.Clock().Now().UnixMilli() {
		t.Fatalf("initialized = %v", rows)
	}
}

func TestS5_RST_5_UploadLengthAndConcurrentRetry(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	name := nameOf("payload")
	path := "index/" + name
	f.do(t, "POST", path, io.NopCloser(strings.NewReader("payload")), 411)
	tooBig, err := f.request(t.Context(), "POST", path, io.LimitReader(repeatZero{}, 129<<20))
	if err != nil {
		t.Fatal(err)
	}
	tooBig.ContentLength = 129 << 20
	tooBig.Header.Set("Expect", "100-continue")
	res, err := f.client.Do(tooBig)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 413 {
		t.Fatalf("oversize status = %d", res.StatusCode)
	}
	results := make(chan int, 2)
	for range 2 {
		go func() {
			req, err := f.request(t.Context(), "POST", path, bytes.NewReader([]byte("payload")))
			if err != nil {
				results <- 0
				return
			}
			res, err := f.client.Do(req)
			if err != nil {
				results <- 0
				return
			}
			_ = res.Body.Close()
			results <- res.StatusCode
		}()
	}
	for range 2 {
		if status := <-results; status != 200 {
			t.Fatalf("retry status = %d", status)
		}
	}
	items, err := os.ReadDir(filepath.Join(f.root, "restic", f.server, "index"))
	if err != nil || len(items) != 1 || items[0].Name() != name {
		t.Fatalf("index = %v, %v", items, err)
	}
}

type repeatZero struct{}

func (repeatZero) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestS5_WIRE_1_StorageStartupCleanup(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	tmp := filepath.Join(f.root, "restic", f.server, ".tmp")
	if err := os.WriteFile(filepath.Join(tmp, "partial"), []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.hub.Restart()
	items, err := os.ReadDir(tmp)
	if err != nil || len(items) != 0 {
		t.Fatalf("startup left temp files: %v, %v", items, err)
	}
}

func TestS5_WIRE_1_StorageRequiresSameDevice(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("/proc", filepath.Join(dir, "restic-trash")); err != nil {
		t.Fatal(err)
	}
	storage := backups.NewStorage(dir, nil, nil, nil)
	if err := storage.Start(t.Context()); err == nil || err.Error() != "restic and restic-trash must be on one filesystem" {
		t.Fatalf("device mismatch = %v", err)
	}
}

func TestS5_RST_5_InterruptedUploadsLeaveNoFiles(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	for _, reason := range []string{"short", "canceled", "deadline"} {
		t.Run(reason, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reader, writer := io.Pipe()
			defer writer.Close()
			name := nameOf("longer")
			req, err := f.request(ctx, "POST", "index/"+name, reader)
			if err != nil {
				t.Fatal(err)
			}
			req.ContentLength = 6
			done := make(chan struct{})
			go func() {
				defer close(done)
				if res, err := f.client.Do(req); err == nil {
					_ = res.Body.Close()
				}
			}()
			if _, err := writer.Write([]byte("long")); err != nil {
				t.Fatal(err)
			}
			tmp := filepath.Join(f.root, "restic", f.server, ".tmp")
			waitForTempCount(t, tmp, 1)
			switch reason {
			case "short":
				_ = writer.Close()
			case "canceled":
				cancel()
			case "deadline":
				f.hub.Clock().Advance(15 * time.Minute)
			}
			waitForTempCount(t, tmp, 0)
			_ = writer.Close()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("client did not return after interruption")
			}
			if _, err := os.Stat(filepath.Join(f.root, "restic", f.server, "index", name)); !os.IsNotExist(err) {
				t.Fatalf("interrupted upload landed: %v", err)
			}
		})
	}
}

func waitForTempCount(t *testing.T, dir string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		items, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("temporary files: got %d, want %d", len(items), want)
		}
		time.Sleep(time.Millisecond)
	}
}

func fixtureRestic(t *testing.T, f storageFixture) func(string, string, ...string) []byte {
	t.Helper()
	binary, cert := fixtureResticPaths(t, f)
	home := t.TempDir()
	return func(username, password string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), binary, append([]string{"--cacert", cert, "-o", "rest.connections=2", "--json"}, args...)...)
		cmd.Env = []string{
			"RESTIC_REPOSITORY=rest:" + f.url(), "RESTIC_REST_USERNAME=" + username,
			"RESTIC_REST_PASSWORD=" + password, "RESTIC_PASSWORD=fixture-repository-password", "HOME=" + home, "TZ=UTC",
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("restic %s: %v: %s", args[0], err, strings.ReplaceAll(string(out), password, "[redacted]"))
		}
		return out
	}
}

func resticBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("WATCHET_TEST_RESTIC")
	if binary == "" {
		binary = filepath.Join("..", "..", "..", ".cache", "restic", installer.ResticVersion, "restic")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(binary); err != nil {
		t.Fatalf("build the pinned restic with make restic-bin: %v", err)
	}
	return binary
}

func fixtureResticPaths(t *testing.T, f storageFixture) (binary, cert string) {
	t.Helper()
	binary = resticBinary(t)
	req, err := f.request(t.Context(), "GET", "keys/", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	cert = filepath.Join(t.TempDir(), "fixture.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: res.TLS.PeerCertificates[0].Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	return binary, cert
}

func TestS5_RST_2_S5_RST_5_RealRestic(t *testing.T) {
	f := newStorageFixture(t)
	run := fixtureRestic(t, f)
	run(f.server, f.token, "init")
	file := filepath.Join(t.TempDir(), "fixture.sql")
	if err := os.WriteFile(file, []byte("SELECT 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(f.server, f.token, "backup", file)
	if out := run(f.server, f.token, "snapshots"); !bytes.Contains(out, []byte("fixture.sql")) {
		t.Fatalf("snapshots = %s", out)
	}
}
