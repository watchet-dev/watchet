//go:build itest

package acceptance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/release"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/test/hubtest"
)

const agentEnroll = hubtest.API + "/agent/enroll"

func agentBinary(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../../dist/watchet-agent-test")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func processEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(s, "WATCHET_") })
}

type agentProcess struct {
	logFile string
	dataDir string
	done    chan struct{}
	process *os.Process
	started time.Time
}

func startTestAgent(t *testing.T, dir string, env ...string) agentProcess {
	t.Helper()
	log, err := os.CreateTemp(t.TempDir(), "agent-log")
	if err != nil {
		t.Fatal(err)
	}
	p := agentProcess{logFile: log.Name(), dataDir: dir, done: make(chan struct{})}
	cmd := exec.CommandContext(t.Context(), agentBinary(t), "run")
	// The default cache, /var/cache/watchet-agent, belongs to an installed agent where one runs on the test host.
	cmd.Env = append(processEnv(), "WATCHET_AGENT_CACHE="+filepath.Join(t.TempDir(), "cache"))
	cmd.Env = append(cmd.Env, env...)
	cmd.Env = append(cmd.Env, "WATCHET_AGENT_DATA_DIR="+dir)
	cmd.Stdout, cmd.Stderr = log, log
	p.started = time.Now()
	err = cmd.Start()
	closeErr := log.Close()
	if err != nil {
		t.Fatal(err)
	}
	p.process = cmd.Process
	go func() { defer close(p.done); _ = cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-p.done })
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	return p
}

func awaitAgentCondition(t *testing.T, budget time.Duration, p agentProcess, label string, check func() bool) {
	t.Helper()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !check() {
		select {
		case <-timer.C:
			t.Fatalf("%s did not happen within %s", label, budget)
		case <-p.done:
			t.Fatalf("agent exited before %s", label)
		case <-tick.C:
		}
	}
}

type agentHub struct {
	t     *testing.T
	hub   *hubtest.Hub
	admin *http.Client
	base  string
}

func newAgentHub(t *testing.T) agentHub {
	t.Helper()
	return startAgentHub(t, "watchet")
}

func startAgentHub(t *testing.T, binary string) agentHub {
	t.Helper()
	h := hubtest.New(t, binary)
	h.Env = []string{"WATCHET_LOG_LEVEL=debug"}
	h.StartReady(3 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	var w workspace
	h.Do(admin, http.MethodPost, hubtest.API+"/workspaces", map[string]string{"name": "Agents", "slug": "agents"}).
		Want(t, 201, "").Decode(t, &w)
	base := hubtest.API + "/w/" + w.Slug
	return agentHub{t, h, admin, base}
}

func (a agentHub) create() (servers.Enrollment, []byte) {
	a.t.Helper()
	var issue servers.Enrollment
	r := a.hub.Do(a.admin, http.MethodPost, a.base+"/servers", map[string]any{"name": "pi", "tags": []string{"edge"}}).Want(a.t, 201, "")
	r.Decode(a.t, &issue)
	// A build without a tag has no install command (S8-HUB-3); a tagged one names its release and this hub.
	command := strings.HasPrefix(issue.InstallCmd, "curl -fsSL '"+release.Repository+"/releases/download/v") &&
		strings.HasSuffix(issue.InstallCmd, "/install-agent.sh' | sudo sh -s -- --hub '"+a.hub.Origin+"' --enroll "+issue.Code)
	if issue.Server == nil || !strings.HasPrefix(issue.Code, "wte_") || issue.InstallCmd != "" && !command {
		a.t.Fatal("invalid server creation fields")
	}
	a.requireHash(issue.Server.ID, issue.Code, false)
	return issue, r.Body
}

func (a agentHub) requireHash(id, secret string, enrolled bool) int64 {
	a.t.Helper()
	var generation int64
	dbQuery(a.t, a.hub.Dir, func(ctx context.Context, q db.Querier) error {
		var token, code []byte
		if err := q.QueryRowContext(ctx, "SELECT token_gen,token_hash,enroll_code_hash FROM servers WHERE id=?", id).Scan(&generation, &token, &code); err != nil {
			return err
		}
		used, absent := code, token
		if enrolled {
			used, absent = token, code
		}
		sum := sha256.Sum256([]byte(secret))
		if !bytes.Equal(used, sum[:]) || len(absent) != 0 {
			return errors.New("server credentials are not stored only in the expected SHA-256 column")
		}
		return nil
	})
	return generation
}

func (a agentHub) enroll(code string) (servers.Enrolled, []byte) {
	a.t.Helper()
	var agent servers.Enrolled
	r := a.hub.Do(a.hub.Client(), http.MethodPost, agentEnroll, map[string]string{"code": code, "hostname": "pi"}).Want(a.t, 200, "")
	r.Decode(a.t, &agent)
	if !strings.HasPrefix(agent.Token, "wta_") || len(agent.Token) != 47 || agent.HubURL != a.hub.Origin {
		a.t.Fatal("invalid enrollment response")
	}
	return agent, r.Body
}

func (a agentHub) awaitConnected(path string, p agentProcess) servers.Server {
	a.t.Helper()
	var item servers.Server
	deadline := p.started.Add(3 * time.Second)
	awaitAgentCondition(a.t, time.Until(deadline), p, "welcome", func() bool {
		a.hub.Do(a.admin, http.MethodGet, path, nil).Want(a.t, 200, "").Decode(a.t, &item)
		return item.Connected && item.AgentVersion != "" && len(item.HostInfo) > 2
	})
	if time.Now().After(deadline) {
		a.t.Fatal("agent start to welcome exceeded 3 seconds")
	}
	var host struct{ Hostname string }
	hubtest.Response{Body: item.HostInfo}.Decode(a.t, &host)
	expected, err := os.Hostname()
	if err != nil || host.Hostname != expected {
		a.t.Fatal("connected server did not report its hostname")
	}
	return item
}

func TestS1_A9_S1_A10_S1_A16_S1_5_S1_6_AgentEnrollmentAndRotation(t *testing.T) {
	a := newAgentHub(t)
	h := a.hub
	issue, created := a.create()
	first, enrolled := a.enroll(issue.Code)
	generation := a.requireHash(first.ServerID, first.Token, true)
	path := a.base + "/servers/" + first.ServerID
	env := "WATCHET_HUB_URL=" + h.Origin
	p := startTestAgent(t, t.TempDir(), env, "WATCHET_AGENT_TOKEN="+first.Token)
	a.awaitConnected(path, p)
	info := a.agentInfo(path)
	used := h.Do(h.Client(), http.MethodPost, agentEnroll, map[string]string{"code": issue.Code, "hostname": "pi"}).Want(t, 403, "enroll_invalid")

	confirm := h.Confirm(a.admin, hubtest.Password, "server.rotate_token", first.ServerID)
	var rotation servers.Enrollment
	rotated := h.Do(a.admin, http.MethodPost, path+"/rotate-token", nil, "X-Watchet-Confirm", confirm).Want(t, 200, "")
	revoked := time.Now()
	rotated.Decode(t, &rotation)
	awaitAgentCondition(t, time.Second, p, "revocation close and agent warning", func() bool {
		return strings.Contains(h.Logs(), `"msg":"agent session closed"`) &&
			strings.Contains(h.Logs(), `"code":4003`) &&
			bytes.Contains(mustRead(t, p.logFile), []byte("token rejected"))
	})
	select {
	case <-p.done:
		t.Fatal("agent exited after revocation")
	default:
	}
	oldDial := h.Do(h.Client(), http.MethodGet, hubtest.API+"/agent/ws", nil, "Authorization", "Bearer "+first.Token).Want(t, 401, "")
	if elapsed := time.Since(revoked); elapsed > time.Second {
		t.Fatalf("old session close and token rejection took %s after rotation", elapsed)
	}
	a.requireHash(first.ServerID, rotation.Code, false)
	second, reEnrolled := a.enroll(rotation.Code)
	if second.Token == first.Token || second.ServerID != first.ServerID || a.requireHash(second.ServerID, second.Token, true) != generation+2 {
		t.Fatal("rotation did not replace the token and increment its generation twice")
	}
	repeat := h.Do(h.Client(), http.MethodPost, agentEnroll, map[string]string{"code": rotation.Code, "hostname": "pi"}).Want(t, 403, "enroll_invalid")
	if err := p.process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("revoked agent did not stop after SIGTERM")
	}
	next := startTestAgent(t, p.dataDir, env, "WATCHET_AGENT_TOKEN="+second.Token)
	item := a.awaitConnected(path, next)
	if item.Name != "pi" || !slices.Equal(item.Tags, []string{"edge"}) {
		t.Fatal("server identity changed during token rotation")
	}
	verifyAgentCanaries(t, a, path, []agentProcess{p, next}, [][]byte{
		[]byte(issue.Code), []byte(first.Token), []byte(rotation.Code), []byte(second.Token),
	}, [][]byte{created, enrolled, rotated.Body, reEnrolled}, [][]byte{info, a.agentInfo(path), used.Body, oldDial.Body, repeat.Body})
}

func (a agentHub) agentInfo(path string) []byte {
	a.t.Helper()
	r := a.hub.Do(a.admin, http.MethodPost, path+"/commands", map[string]any{"name": "agent.info", "args": struct{}{}}).
		Want(a.t, 200, "")
	var command struct {
		State  string
		Result struct {
			Version string `json:"agent_version"`
			Uptime  *int64 `json:"uptime_s"`
		}
	}
	r.Decode(a.t, &command)
	if command.State != "done" || command.Result.Version == "" || command.Result.Uptime == nil {
		a.t.Fatal("agent.info did not report the agent version and uptime")
	}
	return r.Body
}

func verifyAgentCanaries(t *testing.T, a agentHub, path string, agents []agentProcess, secrets, credentialResponses, otherResponses [][]byte) {
	t.Helper()
	h := a.hub
	for i, body := range credentialResponses {
		for j, secret := range secrets {
			if i != j {
				refuseCanaries(t, "credential response", body, secret)
			}
		}
	}
	for _, suffix := range []string{path, path + "/commands", a.base + "/servers", a.base + "/audit"} {
		r := h.Do(a.admin, http.MethodGet, suffix, nil).Want(t, 200, "")
		otherResponses = append(otherResponses, r.Body)
	}
	for _, body := range otherResponses {
		refuseCanaries(t, "non-credential response", body, secrets...)
	}
	dbQuery(t, h.Dir, func(ctx context.Context, q db.Querier) error {
		var audit string
		if err := q.QueryRowContext(ctx, "SELECT json_group_array(json_array(actor,ip,workspace_id,action,target_type,target_id,meta)) FROM audit_log").Scan(&audit); err != nil {
			return err
		}
		refuseCanaries(t, "audit rows", []byte(audit), secrets...)
		return nil
	})
	var backup struct{ Name string }
	r := h.Do(a.admin, http.MethodPost, hubtest.API+"/self-backups", nil).Want(t, 201, "")
	refuseCanaries(t, "backup response", r.Body, secrets...)
	r.Decode(t, &backup)
	readArchive(t, filepath.Join(h.Dir, "backups", backup.Name), secrets...)
	for _, name := range []string{"watchet.db", "watchet.db-wal"} {
		refuseCanaries(t, name, mustRead(t, filepath.Join(h.Dir, name)), secrets...)
	}
	refuseCanaries(t, "hub log", []byte(h.Logs()), secrets...)
	for _, agent := range agents {
		refuseCanaries(t, "agent log", mustRead(t, agent.logFile), secrets...)
		for _, dir := range []string{"spool", "journal"} {
			directory := filepath.Join(agent.dataDir, dir)
			entries, err := os.ReadDir(directory)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				refuseCanaries(t, dir, mustRead(t, filepath.Join(directory, e.Name())), secrets...)
			}
		}
	}
}

func TestAgentEnrollCLI(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("enrollment CLI requires root")
	}
	if _, err := user.LookupGroup("watchet-agent"); err != nil {
		t.Skip("enrollment CLI requires the watchet-agent group")
	}
	a := newAgentHub(t)
	issue, _ := a.create()
	dir := t.TempDir()
	args := []string{"enroll", "--hub-url", a.hub.Origin, "--code", issue.Code, "--config-dir", dir}
	cmd := exec.CommandContext(t.Context(), agentBinary(t), args...)
	cmd.Env = processEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		refuseCanaries(t, "enroll CLI output", out, []byte(issue.Code))
		t.Fatalf("enroll CLI failed: %v: %s", err, out)
	}
	file := filepath.Join(dir, "agent.env")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("agent.env mode %o", info.Mode().Perm())
	}
	body := string(mustRead(t, file))
	_, token, _ := strings.Cut(body, "WATCHET_AGENT_TOKEN=")
	token = strings.TrimSpace(token)
	a.requireHash(issue.Server.ID, token, true)
	p := startTestAgent(t, t.TempDir(), strings.Split(strings.TrimSpace(body), "\n")...)
	a.awaitConnected(a.base+"/servers/"+issue.Server.ID, p)
	a.hub.Do(a.hub.Client(), http.MethodPost, agentEnroll, map[string]string{"code": issue.Code, "hostname": "pi"}).
		Want(t, 403, "enroll_invalid")
}
