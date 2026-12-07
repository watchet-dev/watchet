//go:build itest || memtest || dbtest

// Package backupstest holds REST and process helpers for backup acceptance tests.
package backupstest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/test/hubtest"
)

type Client struct {
	HTTP                    *http.Client
	URL, Username, Password string
}

type Response struct {
	Status  int
	Body    []byte
	Elapsed time.Duration
}

func (c Client) Request(ctx context.Context, method, path string, body io.Reader, headers ...string) (Response, error) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, body)
	if err != nil {
		return Response{}, err
	}
	if c.Username != "" {
		req.SetBasicAuth(c.Username, c.Password)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()
	const maxResponse = 4 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if len(data) > maxResponse {
		return Response{}, errors.New("test response exceeded 4 MiB")
	}
	return Response{res.StatusCode, data, time.Since(start)}, err
}

func (c Client) Want(t *testing.T, status int, method, path string, body io.Reader, headers ...string) []byte {
	t.Helper()
	res, err := c.Request(t.Context(), method, path, body, headers...)
	if err != nil || res.Status != status {
		t.Fatalf("%s %s = %d, expected %d (%v)", method, path, res.Status, status, err)
	}
	return res.Body
}

func Artifact(t *testing.T, name string) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for d := wd; d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return filepath.Join(d, "dist", name)
		}
	}
	t.Fatal("repository root not found")
	return ""
}

func ResticBinary(t *testing.T) string {
	t.Helper()
	path := os.Getenv("WATCHET_TEST_RESTIC")
	if path == "" {
		t.Fatal("pinned restic is required: use make restic-bin and set WATCHET_TEST_RESTIC")
	}
	return path
}

func Enroll(t *testing.T, h *hubtest.Hub, c *http.Client, base, name string) servers.Enrolled {
	t.Helper()
	var issue servers.Enrollment
	h.Do(c, http.MethodPost, base+"/servers", map[string]string{"name": name}).Want(t, 201, "").Decode(t, &issue)
	var enrolled servers.Enrolled
	h.Do(h.Client(), http.MethodPost, hubtest.API+"/agent/enroll", map[string]string{"code": issue.Code, "hostname": name}).Want(t, 200, "").Decode(t, &enrolled)
	return enrolled
}

func Poll(t *testing.T, timeout time.Duration, message string, fn func() bool) {
	t.Helper()
	c := clock.Real()
	ctx, cancel := clock.WithTimeout(t.Context(), c, timeout)
	defer cancel()
	for !fn() {
		if c.Sleep(ctx, 100*time.Millisecond) != nil {
			t.Fatal(message)
		}
	}
}

type Agent struct {
	Dir, Etc, State, Log string
	Binary, Restic       string
	Origin               string
	Enrolled             servers.Enrolled
	Env                  []string
}

func NewAgent(t *testing.T, origin string, enrolled servers.Enrolled) Agent {
	t.Helper()
	return NewAgentAt(t, t.TempDir(), origin, enrolled)
}

func NewAgentAt(t *testing.T, dir, origin string, enrolled servers.Enrolled) Agent {
	t.Helper()
	a := Agent{
		Dir: dir, Etc: filepath.Join(dir, "etc"), State: filepath.Join(dir, "state"), Log: filepath.Join(dir, "agent.log"),
		Binary: Artifact(t, "watchet-agent-test"), Restic: ResticBinary(t), Origin: origin, Enrolled: enrolled,
	}
	for _, dir := range []string{a.Etc, a.State, filepath.Join(a.Etc, "secrets"), filepath.Join(a.Dir, "cache")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	Write(t, filepath.Join(a.Etc, "agent.env"), fmt.Sprintf("WATCHET_HUB_URL=%s\nWATCHET_AGENT_TOKEN=%s\n", origin, enrolled.Token), 0o640)
	return a
}

func Write(t *testing.T, path, value string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), mode); err != nil {
		t.Fatal(err)
	}
}

func (a Agent) Command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := fixtureCommand(ctx, a.Binary, args...)
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + a.Dir, "WATCHET_AGENT_RESTIC=" + a.Restic, "WATCHET_AGENT_ETC=" + a.Etc,
		"WATCHET_AGENT_CACHE=" + filepath.Join(a.Dir, "cache"), "WATCHET_AGENT_DATA_DIR=" + a.State,
		"WATCHET_HUB_URL=" + a.Origin, "WATCHET_AGENT_TOKEN=" + a.Enrolled.Token,
	}, a.Env...)
	return cmd
}

func fixtureCommand(ctx context.Context, binary string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "env", "--")
	cmd.Args = append(append(cmd.Args, binary), args...)
	return cmd
}

func (a Agent) Start(t *testing.T) func() {
	t.Helper()
	_, stop := a.StartProcess(t)
	return stop
}

func (a Agent) StartProcess(t *testing.T) (int, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cmd := a.Command(ctx, "run")
	log, err := os.Create(a.Log)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = log, log
	if err = cmd.Start(); err != nil {
		cancel()
		_ = log.Close()
		t.Fatal(err)
	}
	_ = log.Close()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return cmd.Process.Pid, stop
}

func Restic(t *testing.T, a Agent, repository, username, password string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := fixtureCommand(ctx, a.Restic, append([]string{"--no-cache", "-o", "rest.connections=2"}, args...)...)
	cmd.Env = []string{
		"HOME=" + a.Dir, "RESTIC_REPOSITORY=" + repository, "RESTIC_REST_USERNAME=" + username,
		"RESTIC_REST_PASSWORD=" + password, "RESTIC_PASSWORD_FILE=" + filepath.Join(a.Etc, "secrets", "restic.pw"),
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("restic %s: %v", args[0], err)
	}
	return out
}
