//go:build itest || memtest

// Package hubtest runs a built watchet binary for black-box checks.
package hubtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	API      = "/api/watchet"
	Email    = "admin@acceptance.test"
	Password = "acceptance fixture password"
)

type output struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *output) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

type Hub struct {
	T *testing.T

	Binary, Dir, Origin, Address string
	Env                          []string
	log                          *output
	cmd                          *exec.Cmd
	exit                         chan struct{}
	status                       int
}

func New(t *testing.T, artifact string) *Hub {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	binary, err := filepath.Abs(filepath.Join("../../dist", artifact))
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + address
	h := &Hub{T: t, Binary: binary, Dir: filepath.Join(t.TempDir(), "data"), Address: address, Origin: origin}
	if err := os.Mkdir(h.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if h.cmd != nil {
			h.Kill()
		}
	})
	return h
}

func (h *Hub) commandEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool { return strings.HasPrefix(entry, "WATCHET_") })
	return append(env, "WATCHET_HTTP="+h.Address, "WATCHET_PUBLIC_URL="+h.Origin, "WATCHET_MIN_FREE_MB=0", "WATCHET_LOG_FORMAT=json")
}

func (h *Hub) Start() {
	h.T.Helper()
	if h.cmd != nil {
		h.T.Fatal("already started")
	}
	h.log = new(output)
	h.exit = make(chan struct{})
	h.cmd = &exec.Cmd{
		Path: h.Binary, Args: []string{h.Binary, "serve", "--dir", h.Dir},
		Env: append(h.commandEnv(), h.Env...), Stdout: h.log, Stderr: h.log,
	}
	if err := h.cmd.Start(); err != nil {
		h.cmd = nil
		h.T.Fatal(err)
	}
	cmd, done := h.cmd, h.exit
	go func() {
		_ = cmd.Wait()
		h.status = cmd.ProcessState.ExitCode()
		close(done)
	}()
}

func (h *Hub) StartReady(budget time.Duration) {
	h.T.Helper()
	start := time.Now()
	h.Start()
	h.PollHealth(budget, http.StatusOK)
	h.T.Logf("health reached 200 after %s", time.Since(start))
}

func (h *Hub) PollHealth(budget time.Duration, status int) {
	h.T.Helper()
	ctx, cancel := context.WithTimeout(h.T.Context(), budget)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	c := h.Client()
	for {
		q, err := http.NewRequestWithContext(ctx, "GET", h.Origin+API+"/health", nil)
		if err != nil {
			h.T.Fatal(err)
		}
		res, err := c.Do(q)
		if err == nil {
			_, readErr := io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if readErr == nil && res.StatusCode == status {
				return
			}
		}
		select {
		case <-h.exit:
			h.T.Fatalf("hub exited %d before health returned %d", h.status, status)
		case <-ctx.Done():
			h.T.Fatalf("health did not return %d: %v", status, ctx.Err())
		case <-ticker.C:
		}
	}
}

func (h *Hub) Signal(sig os.Signal) {
	h.T.Helper()
	if err := h.cmd.Process.Signal(sig); err != nil && !errors.Is(err, os.ErrProcessDone) {
		h.T.Fatal(err)
	}
}

func (h *Hub) PID() int { return h.cmd.Process.Pid }

func (h *Hub) Wait(budget time.Duration) int {
	h.T.Helper()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case <-h.exit:
		h.cmd = nil
		return h.status
	case <-timer.C:
		h.T.Fatal("hub process did not exit by deadline")
		return -1
	}
}

func (h *Hub) Stop() {
	h.T.Helper()
	h.Signal(syscall.SIGTERM)
	if exit := h.Wait(10 * time.Second); exit != 0 {
		h.T.Fatalf("SIGTERM exit %d", exit)
	}
}

func (h *Hub) Kill() {
	h.T.Helper()
	h.Signal(os.Kill)
	h.Wait(5 * time.Second)
}

func (h *Hub) Logs() string { return h.log.text() }

var codePattern = regexp.MustCompile(`"setup_code":"([A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4})"`)

func (h *Hub) SetupCode() string {
	h.T.Helper()
	match := codePattern.FindStringSubmatch(h.Logs())
	if len(match) != 2 {
		h.T.Fatal("startup log did not contain a setup code")
	}
	return match[1]
}

func (h *Hub) Client() *http.Client {
	h.T.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		h.T.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 20 * time.Second}
}

type Response struct {
	Status  int
	Header  http.Header
	Body    []byte
	Cookies []*http.Cookie
}

func (r Response) Code() string {
	var body struct{ Code string }
	_ = json.Unmarshal(r.Body, &body)
	return body.Code
}

func (r Response) Decode(t *testing.T, dest any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, dest); err != nil {
		t.Fatal("invalid JSON response")
	}
}

func (r Response) Want(t *testing.T, status int, code string) Response {
	t.Helper()
	if r.Status != status || code != "" && r.Code() != code {
		t.Fatalf("HTTP %d %s, want %d %s", r.Status, r.Code(), status, code)
	}
	return r
}

func (h *Hub) Request(ctx context.Context, c *http.Client, method, path string, body any, headers ...string) (Response, error) {
	var reader io.Reader
	if body != nil {
		if raw, ok := body.([]byte); ok {
			reader = bytes.NewReader(raw)
		} else {
			data, err := json.Marshal(body)
			if err != nil {
				return Response{}, err
			}
			reader = bytes.NewReader(data)
		}
	}
	q, err := http.NewRequestWithContext(ctx, method, h.Origin+path, reader)
	if err != nil {
		return Response{}, err
	}
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	q.Header.Set("Origin", h.Origin)
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			q.Host = headers[i+1]
		} else {
			q.Header.Set(headers[i], headers[i+1])
		}
	}
	res, err := c.Do(q)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return Response{res.StatusCode, res.Header, data, res.Cookies()}, err
}

func (h *Hub) Do(c *http.Client, method, path string, body any, headers ...string) Response {
	h.T.Helper()
	resp, err := h.Request(h.T.Context(), c, method, path, body, headers...)
	if err != nil {
		h.T.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

func SetupBody(code, password string) map[string]string {
	return map[string]string{
		"code": code, "email": Email, "password": password, "name": "Admin", "lang": "en",
		"tz": "UTC", "workspace_name": "Initial workspace", "workspace_slug": "initial",
	}
}

func (h *Hub) Setup(c *http.Client) Response {
	h.T.Helper()
	return h.Do(c, "POST", API+"/setup", SetupBody(h.SetupCode(), Password)).Want(h.T, 201, "")
}

func (h *Hub) Login(c *http.Client, email, password string, headers ...string) Response {
	h.T.Helper()
	return h.Do(c, "POST", API+"/auth/login", map[string]string{"email": email, "password": password}, headers...)
}

func (h *Hub) Confirm(c *http.Client, password, action, target string) string {
	h.T.Helper()
	r := h.Do(c, "POST", API+"/auth/confirm", map[string]string{"password": password, "action": action, "target": target}).
		Want(h.T, 200, "")
	var result struct {
		Token string `json:"confirm_token"`
	}
	r.Decode(h.T, &result)
	if result.Token == "" {
		h.T.Fatal("empty confirmation token")
	}
	return result.Token
}

func (h *Hub) CLI(stdin string, args ...string) (stdout, stderr string, exit int) {
	h.T.Helper()
	ctx, cancel := context.WithTimeout(h.T.Context(), 15*time.Second)
	defer cancel()
	var out, errs bytes.Buffer
	cmd := &exec.Cmd{
		Path: h.Binary, Args: append(append([]string{h.Binary}, args...), "--dir", h.Dir),
		Env: append(h.commandEnv(), h.Env...), Stdin: strings.NewReader(stdin),
		Stdout: &out, Stderr: &errs,
	}
	if err := cmd.Start(); err != nil {
		h.T.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var status *exec.ExitError
		if err != nil && !errors.As(err, &status) {
			h.T.Fatal(err)
		}
		return out.String(), errs.String(), cmd.ProcessState.ExitCode()
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		h.T.Fatalf("CLI command did not finish: %v (process wait: %v)", ctx.Err(), <-done)
		return "", "", -1
	}
}
