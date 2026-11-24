//go:build proxytest

package proxy

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

const (
	uiOrigin      = "https://watchet.test"
	machineOrigin = "https://machine.watchet.test"
	api           = "/api/watchet"
)

type stack struct {
	t                *testing.T
	composeArgs, env []string
	hubID, caddyID   string
	client           *http.Client
}

type reply struct {
	status  int
	headers http.Header
	cookies []*http.Cookie
	body    []byte
}

func TestS0_DEP_1_S0_DEP_2_RuntimeAndDownloads(t *testing.T) {
	s := startStack(t, true, fixtureDB(t))
	type mount struct {
		Type, Destination string
		RW                bool
	}
	var hub struct {
		Config struct {
			User        string
			Env         []string
			Healthcheck struct{ Test []string }
		}
		HostConfig struct {
			ReadonlyRootfs       bool
			Tmpfs                map[string]string
			CapDrop, SecurityOpt []string
			PortBindings         map[string]json.RawMessage
		}
		Mounts []mount
	}
	s.inspect(s.hubID, &hub)
	if strings.SplitN(hub.Config.User, ":", 2)[0] != "65532" {
		t.Errorf("container UID = %q", hub.Config.User)
	}
	if !slices.Equal(hub.Config.Healthcheck.Test, []string{"CMD", "/watchet", "healthcheck"}) {
		t.Errorf("healthcheck = %v", hub.Config.Healthcheck.Test)
	}
	host := hub.HostConfig
	_, temp := host.Tmpfs["/tmp"]
	if !host.ReadonlyRootfs || !temp || !slices.Contains(host.CapDrop, "ALL") ||
		(!slices.Contains(host.SecurityOpt, "no-new-privileges:true") && !slices.Contains(host.SecurityOpt, "no-new-privileges=true")) ||
		len(host.PortBindings) != 0 {
		t.Errorf("hub isolation settings = %+v", host)
	}
	if !slices.ContainsFunc(hub.Mounts, func(m mount) bool {
		return m.Type == "volume" && m.Destination == "/data" && m.RW
	}) {
		t.Error("hub has no writable named volume on /data")
	}
	var caddy struct {
		NetworkSettings struct {
			Networks map[string]struct {
				IPAddress  string
				IPAMConfig struct{ IPv4Address string }
			}
		}
	}
	s.inspect(s.caddyID, &caddy)
	if len(caddy.NetworkSettings.Networks) != 1 {
		t.Fatalf("Caddy networks = %v", caddy.NetworkSettings.Networks)
	}
	for _, network := range caddy.NetworkSettings.Networks {
		if network.IPAddress == "" || network.IPAddress != network.IPAMConfig.IPv4Address ||
			!slices.Contains(hub.Config.Env, "WATCHET_TRUSTED_PROXIES="+network.IPAddress) {
			t.Error("trusted proxies do not match Caddy's fixed address")
		}
	}
	checkDownload(t, s.request("GET", machineOrigin+"/dl/agent/arm64", nil, "", ""), 200)
	for _, endpoint := range []string{"/", api + "/me"} {
		if got := s.request("GET", machineOrigin+endpoint, nil, "", ""); got.status != 404 || got.headers.Get("X-Request-Id") != "" {
			t.Errorf("machine %s: expected Caddy to return 404, got HTTP %d with hub request ID %q",
				endpoint, got.status, got.headers.Get("X-Request-Id"))
		}
	}
	if got := s.request("GET", uiOrigin+"/", nil, "", ""); got.status != 200 {
		t.Errorf("UI shell = %d", got.status)
	}
}

func TestDockerMemoryLimit(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "docker", "info", "--format", "{{.MemoryLimit}}")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("read Docker memory limit capability: %v", err)
	}
	supported, err := strconv.ParseBool(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("invalid Docker MemoryLimit capability: %v", err)
	}
	if !supported {
		t.Skip("Docker daemon reports MemoryLimit=false (memory cgroup unavailable)")
	}
	s := startStack(t, false, nil)
	var hub struct{ HostConfig struct{ Memory int64 } }
	s.inspect(s.hubID, &hub)
	if hub.HostConfig.Memory != 200*1024*1024 {
		t.Errorf("container memory limit = %d, want 209715200", hub.HostConfig.Memory)
	}
}

func TestS0_DEP_1_ContainerHealthy(t *testing.T) {
	s := startStack(t, false, nil)
	s.wait("Docker healthcheck", 45*time.Second, func() bool {
		out := s.docker("inspect", "--format", "{{.State.Health.Status}}", s.hubID)
		switch strings.TrimSpace(string(out)) {
		case "unhealthy":
			t.Fatal("Docker healthcheck is unhealthy")
		case "healthy":
			return true
		}
		return false
	})
	var hub struct {
		State struct {
			Health struct {
				Log []struct{ ExitCode int }
			}
		}
	}
	s.inspect(s.hubID, &hub)
	results := hub.State.Health.Log
	if len(results) == 0 || results[len(results)-1].ExitCode != 0 {
		t.Fatal("Docker did not record a successful healthcheck CLI exit")
	}
	t.Log("Docker recorded a successful healthcheck CLI exit")
}

func TestS0_A14_ProxyAuth(t *testing.T) {
	for _, mode := range []struct {
		name  string
		split bool
	}{{"single", false}, {"split", true}} {
		t.Run(mode.name, func(t *testing.T) {
			s := startStack(t, mode.split, nil)
			var code string
			pattern := regexp.MustCompile(`[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){2}`)
			s.wait("setup code", 10*time.Second, func() bool {
				code = pattern.FindString(string(s.compose("logs", "--no-log-prefix", "watchet")))
				return code != ""
			})
			const email, password = "admin@watchet.test", "ProxyTest-Only-42"
			setup := map[string]string{
				"code": code, "email": email, "password": password, "name": "Proxy Admin",
				"tz": "UTC", "lang": "en", "workspace_name": "Proxy", "workspace_slug": "proxy",
			}
			created := s.request("POST", uiOrigin+api+"/setup", setup, uiOrigin, "9.9.9.9")
			setupSession := assertSecureCookie(t, created, 201)
			t.Log("setup set a secure __Host-wt_session cookie")
			s.requestWant("GET", uiOrigin+api+"/me", 200)

			login := map[string]string{"email": email, "password": password}
			signedIn := s.request("POST", uiOrigin+api+"/auth/login", login, uiOrigin, "9.9.9.9")
			if loginSession := assertSecureCookie(t, signedIn, 200); loginSession == setupSession {
				t.Fatal("sign-in reused the setup session")
			}
			t.Log("sign-in set a distinct secure __Host-wt_session cookie")
			denied := s.request("POST", uiOrigin+api+"/auth/login", login, "https://evil.example", "")
			if denied.status != 403 || codeFrom(denied.body) != "cross_origin" {
				t.Errorf("foreign Origin: %d %s", denied.status, codeFrom(denied.body))
			}
			t.Log("cross-origin sign-in refused")
			s.requestWant("GET", uiOrigin+api+"/me", 200)

			audit := s.request("GET", uiOrigin+api+"/audit?action=auth.login", nil, "", "")
			var page struct{ Items []struct{ IP string } }
			clientIP := signedIn.headers.Get("X-Watchet-Test-Remote")
			if audit.status != 200 || json.Unmarshal(audit.body, &page) != nil || len(page.Items) != 1 ||
				page.Items[0].IP != clientIP || net.ParseIP(clientIP) == nil || clientIP == "9.9.9.9" {
				t.Errorf("audit status %d, IPs %v, Caddy client IP %q", audit.status, page.Items, clientIP)
			}
			t.Logf("audit recorded Caddy client IP %s", clientIP)

			login["password"] = "wrong-proxy-password"
			for i := 1; i <= 6; i++ {
				spoofed := fmt.Sprintf("9.9.9.%d", i)
				failed := s.request("POST", uiOrigin+api+"/auth/login", login, uiOrigin, spoofed)
				wantStatus, wantCode := 400, "invalid_credentials"
				if i == 6 {
					wantStatus, wantCode = 429, "rate_limited"
				}
				if failed.status != wantStatus || codeFrom(failed.body) != wantCode ||
					(i == 6 && failed.headers.Get("Retry-After") == "") {
					t.Errorf("login attempt %d: %d %s, want %d %s", i, failed.status, codeFrom(failed.body), wantStatus, wantCode)
				}
			}
			t.Log("spoofed forwarding headers did not change the throttling key")
			for _, path := range []string{"/", api + "/me"} {
				if got := s.request("GET", uiOrigin+path, nil, "", ""); got.status != 200 {
					t.Errorf("UI %s = %d", path, got.status)
				}
				if mode.split {
					if got := s.request("GET", machineOrigin+path, nil, "", ""); got.status != 404 {
						t.Errorf("machine %s = %d", path, got.status)
					}
				}
			}
			downloadOrigin := uiOrigin
			if mode.split {
				downloadOrigin = machineOrigin
			}
			checkDownload(t, s.request("GET", downloadOrigin+"/dl/agent/arm64", nil, "", ""), 200)
		})
	}
}

func assertSecureCookie(t *testing.T, response reply, status int) string {
	t.Helper()
	if response.status != status {
		t.Fatalf("auth response = %d %s, want %d", response.status, codeFrom(response.body), status)
	}
	for _, cookie := range response.cookies {
		if cookie.Name == "__Host-wt_session" && cookie.Secure && cookie.HttpOnly && cookie.Path == "/" &&
			cookie.Domain == "" && cookie.SameSite == http.SameSiteLaxMode && cookie.Value != "" {
			return cookie.Value
		}
	}
	t.Fatal("missing secure host-only session cookie")
	return ""
}

func checkDownload(t *testing.T, response reply, status int) {
	t.Helper()
	sum := fmt.Sprintf("%x", sha256.Sum256(response.body))
	if response.status != status || response.headers.Get("X-Checksum-SHA256") != sum ||
		!bytes.HasPrefix(response.body, []byte("\x7fELF")) {
		t.Errorf("agent via Caddy: status %d, %d bytes, checksum %q", response.status, len(response.body), response.headers.Get("X-Checksum-SHA256"))
	}
}

func codeFrom(body []byte) string {
	var response struct{ Code string }
	_ = json.Unmarshal(body, &response)
	return response.Code
}

func fixtureDB(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	name := filepath.Join(dir, "watchet.db")
	c := clock.Real()
	d, err := db.Open(t.Context(), db.Options{Path: name, Clock: c})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close(context.WithoutCancel(t.Context())) })
	if _, err := d.Migrate(t.Context(), dir, "proxy-fixture"); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		return users.Create(tx.Context(), tx, users.NewUser{
			ID: db.NewID(c), Email: "fixture@watchet.test", PasswordHash: "$argon2id$proxy-fixture",
			Name: "Fixture", TZ: "UTC", Lang: "en", IsAdmin: true,
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	if err := tw.WriteHeader(&tar.Header{Name: "watchet.db", Mode: 0o600, Size: int64(len(data)), Uid: 65532, Gid: 65532}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func startStack(t *testing.T, split bool, fixture []byte) *stack {
	t.Helper()
	config := "Caddyfile"
	machine := ""
	if split {
		config += ".split"
		machine = machineOrigin
	}
	data, err := os.ReadFile(deployment + config)
	if err != nil {
		t.Fatal(err)
	}
	site := regexp.MustCompile(`(?m)^(\{\$WATCHET_[A-Z_]+\}) \{$`)
	data = site.ReplaceAll(data, []byte("${1} {\n\ttls internal\n\theader X-Watchet-Test-Remote {remote_host}"))
	dir := t.TempDir()
	caddyfile := filepath.Join(dir, "Caddyfile")
	if err := os.WriteFile(caddyfile, data, 0o644); err != nil {
		t.Fatal(err)
	}
	project := "watchet-proxy-" + strings.ToLower(db.NewID(clock.Real()))
	s := &stack{
		t:           t,
		composeArgs: []string{"compose", "--progress", "plain", "-p", project, "-f", deployment + "docker-compose.yml", "-f", "compose.yml"},
		env: append(os.Environ(), "WATCHET_DOMAIN=watchet.test", "WATCHET_MACHINE_URL="+machine,
			"PROXY_CADDYFILE="+caddyfile, "PROXY_IMAGE="+project),
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", append(s.composeArgs, "down", "--volumes", "--rmi", "local")...)
		cmd.Env = s.env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("clean up test stack: %v\n%s", err, out)
		}
		cmd = exec.CommandContext(ctx, "docker", "image", "rm", project)
		if out, err := cmd.CombinedOutput(); err != nil && !bytes.Contains(out, []byte("No such image")) {
			t.Errorf("remove test image: %v\n%s", err, out)
		}
	})
	t.Log("Building test image and creating containers")
	build := exec.CommandContext(t.Context(), "docker", append(s.composeArgs, "build", "watchet")...)
	build.Env, build.Stdout, build.Stderr = s.env, os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		t.Fatal(err)
	}
	s.compose("create")
	s.hubID = strings.TrimSpace(string(s.compose("ps", "-a", "-q", "watchet")))
	s.caddyID = strings.TrimSpace(string(s.compose("ps", "-a", "-q", "caddy")))
	if s.hubID == "" || s.caddyID == "" {
		t.Fatal("Compose did not create both containers")
	}
	if fixture != nil {
		cmd := exec.CommandContext(t.Context(), "docker", "cp", "-a", "-", s.hubID+":/data/")
		cmd.Stdin = bytes.NewReader(fixture)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("copy database fixture: %v\n%s", err, out)
		}
	}
	s.compose("start")
	var pem []byte
	s.wait("Caddy internal root certificate", 30*time.Second, func() bool {
		cmd := exec.CommandContext(t.Context(), "docker", "exec", s.caddyID, "cat", "/data/caddy/pki/authorities/local/root.crt")
		pem, err = cmd.Output()
		return err == nil
	})
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		t.Fatal("invalid Caddy root certificate")
	}
	address := strings.TrimSpace(string(s.compose("port", "caddy", "443")))
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.client = &http.Client{Transport: transport, Timeout: 5 * time.Second, Jar: jar}
	s.wait("HTTPS hub health", 30*time.Second, func() bool {
		req, err := http.NewRequestWithContext(t.Context(), "GET", uiOrigin+api+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.client.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		var body struct{ OK bool }
		return res.StatusCode == 200 && json.NewDecoder(res.Body).Decode(&body) == nil && body.OK
	})
	return s
}

func (s *stack) wait(label string, timeout time.Duration, ready func() bool) {
	s.t.Helper()
	s.t.Log("Waiting for " + label)
	ctx, cancel := context.WithTimeout(s.t.Context(), timeout)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for !ready() {
		select {
		case <-ctx.Done():
			s.t.Fatalf("%s did not become ready: %v", label, ctx.Err())
		case <-ticker.C:
		}
	}
}

func (s *stack) compose(args ...string) []byte {
	s.t.Helper()
	return s.docker(append(s.composeArgs, args...)...)
}

func (s *stack) docker(args ...string) []byte {
	s.t.Helper()
	cmd := exec.CommandContext(s.t.Context(), "docker", args...)
	cmd.Env = s.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		// Compose logs can hold the one-time setup code.
		if slices.Contains(args, "logs") {
			s.t.Fatalf("docker compose logs: %v", err)
		}
		s.t.Fatalf("docker %s: %v\n%s", args[0], err, out)
	}
	return out
}

func (s *stack) inspect(id string, out any) {
	s.t.Helper()
	raw := s.docker("inspect", "--format", "{{json .}}", id)
	if err := json.Unmarshal(raw, out); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stack) requestWant(method, target string, status int) {
	s.t.Helper()
	r := s.request(method, target, nil, "", "")
	if r.status != status {
		s.t.Fatalf("%s %s returned %d, want %d", method, target, r.status, status)
	}
}

func (s *stack) request(method, target string, payload map[string]string, origin, spoof string) reply {
	s.t.Helper()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			s.t.Fatal(err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(s.t.Context(), method, target, body)
	if err != nil {
		s.t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if spoof != "" {
		req.Header.Set("X-Forwarded-For", spoof)
	}
	res, err := s.client.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return reply{status: res.StatusCode, headers: res.Header, cookies: res.Cookies(), body: data}
}
