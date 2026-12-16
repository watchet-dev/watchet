package installer

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// scriptFixture runs the rendered install script as root would, inside a fake root: absolute paths move under
// root, real tools are linked into bin and the privileged ones are stubs, and server stands in for both GitHub
// and the hub. curl logs its arguments to curlLog.
type scriptFixture struct {
	t                        *testing.T
	root, bin, path, curlLog string
	env                      []string
}

func newScriptFixture(t *testing.T, server *httptest.Server, agent string, replace ...string) *scriptFixture {
	t.Helper()
	root := t.TempDir()
	f := &scriptFixture{t: t, root: root, bin: filepath.Join(root, "bin"), path: filepath.Join(root, "install.sh"), curlLog: filepath.Join(root, "curl.log")}
	ca := filepath.Join(root, "ca.pem")
	putInstallFixture(t, ca, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})), 0o600)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(agent)))
	script, err := Render(server.URL, "test", Checksums{hash, hash, hash})
	if err != nil {
		t.Fatal(err)
	}
	paths := strings.NewReplacer(append(replace, "/usr/local", root+"/usr/local", "/etc/", root+"/etc/", "/var/", root+"/var/")...)
	putInstallFixture(t, f.path, paths.Replace(string(script)), 0o600)
	for _, dir := range []string{"usr/local/bin", "etc/systemd/system", "bin"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"sha256sum", "cat", "mv", "mktemp", "rm"} {
		f.link(tool)
	}
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Fatal(err)
	}
	putInstallFixture(t, filepath.Join(f.bin, "curl"), "#!/bin/sh\nprintf '%s\\n' \"$*\" >>"+f.curlLog+"\nexec "+curl+" \"$@\"\n", 0o700)
	install, err := exec.LookPath("install")
	if err != nil {
		t.Fatal(err)
	}
	putInstallFixture(t, filepath.Join(f.bin, "install"), "#!/bin/sh\n"+
		"if [ \"$1\" = -d ]; then directory=-d; shift; else directory=; fi\n"+
		"mode=$2; shift 6\nexec "+install+" $directory -m \"$mode\" \"$@\"\n", 0o700)
	for tool, cmd := range map[string]string{
		"id": "echo 0", "uname": "echo x86_64", "getent": "exit 0", "systemctl": "exit 0", "userdel": "exit 0", "groupdel": "exit 0",
	} {
		putInstallFixture(t, filepath.Join(f.bin, tool), "#!/bin/sh\n"+cmd+"\n", 0o700)
	}
	f.env = []string{"PATH=" + f.bin, "CURL_CA_BUNDLE=" + ca, "NO_PROXY=127.0.0.1", "TMPDIR=" + root}
	return f
}

func (f *scriptFixture) link(tool string) {
	f.t.Helper()
	path, err := exec.LookPath(tool)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(f.bin, tool)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *scriptFixture) run(args ...string) (string, error) {
	f.t.Helper()
	cmd := exec.CommandContext(f.t.Context(), "/bin/sh", append([]string{f.path}, args...)...)
	cmd.Env = f.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (f *scriptFixture) missing(path string) {
	f.t.Helper()
	if _, err := os.Stat(filepath.Join(f.root, path)); !os.IsNotExist(err) {
		f.t.Fatalf("expected no file at %s", path)
	}
}

// fakeHub answers enrollment with reply and serves the agent; requests lists what it was asked, in order.
type fakeHub struct {
	*httptest.Server
	mu       sync.Mutex
	requests []string
	reply    func(w http.ResponseWriter, body enrollRequest)
}

type enrollRequest struct {
	Code, Hostname string
	HubURL         string `json:"hub_url"`
}

func newFakeHub(t *testing.T, agent string) *fakeHub {
	h := &fakeHub{}
	h.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.requests = append(h.requests, r.URL.Path)
		h.mu.Unlock()
		switch r.URL.Path {
		case "/releases/download/vtest/watchet-agent-amd64":
			_, _ = w.Write([]byte(agent))
		case "/api/watchet/agent/enroll":
			var body enrollRequest
			if r.Header.Get("Accept") != "text/plain" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("unexpected enrollment request")
			}
			h.reply(w, body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *fakeHub) seen() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.requests, ",")
}

const (
	fixtureCode  = "wte_" + "Cc-_9Cc-_9Cc-_9Cc-_9Cc-_9Cc-_9Cc-_9Cc-_9abc"
	fixtureToken = "wta_" + "Tt_-0Tt_-0Tt_-0Tt_-0Tt_-0Tt_-0Tt_-0Tt_-0xyz"
)

func TestS1_INS_5_EnrollsBeforeDownloadWithoutCodeInArguments(t *testing.T) {
	const agent = "#!/bin/sh\nexit 0\n"
	hub := newFakeHub(t, agent)
	hub.reply = func(w http.ResponseWriter, body enrollRequest) {
		if body.Code != fixtureCode || body.HubURL != hub.URL || body.Hostname != "x86_64" {
			t.Errorf("enrollment body: %+v", body)
		}
		fmt.Fprintf(w, "WATCHET_HUB_URL=%s\nWATCHET_AGENT_TOKEN=%s\n", hub.URL, fixtureToken)
	}
	f := newScriptFixture(t, hub.Server, agent)
	if output, err := f.run("--hub", hub.URL+"/", "--enroll", fixtureCode); err != nil {
		t.Fatalf("install: %v %s", err, output)
	}
	if got := hub.seen(); got != "/api/watchet/agent/enroll,/releases/download/vtest/watchet-agent-amd64" {
		t.Fatalf("requests: %s", got)
	}
	curlArgs, err := os.ReadFile(f.curlLog)
	if err != nil || strings.Contains(string(curlArgs), fixtureCode) || strings.Contains(string(curlArgs), fixtureToken) {
		t.Fatalf("a secret reached curl's arguments: %v %s", err, curlArgs)
	}
	path := filepath.Join(f.root, "etc/watchet-agent/agent.env")
	env, err := os.ReadFile(path)
	if err != nil || string(env) != "WATCHET_HUB_URL="+hub.URL+"\nWATCHET_AGENT_TOKEN="+fixtureToken+"\n" {
		t.Fatalf("agent.env: %v %q", err, env)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Fatalf("agent.env mode: %v", info.Mode())
	}
}

func TestS1_INS_5_RefusedEnrollmentStopsBeforeDownload(t *testing.T) {
	const agent = "#!/bin/sh\nexit 0\n"
	hub := newFakeHub(t, agent)
	f := newScriptFixture(t, hub.Server, agent)
	for _, tc := range []struct {
		name, hub, want string
		reply           func(w http.ResponseWriter, body enrollRequest)
	}{
		{
			"used code", hub.URL, "The enrollment code was already used or has expired. If you did not use it, rotate the server's token in the hub.",
			func(w http.ResponseWriter, _ enrollRequest) {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, "WATCHET_ERROR=enroll_invalid\n")
			},
		},
		{
			"other origin", hub.URL, "This hub enrolls agents at https://hub.example.com. The code is still valid: run the command again with --hub 'https://hub.example.com'",
			func(w http.ResponseWriter, _ enrollRequest) {
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, "WATCHET_ERROR=hub_url_mismatch\nWATCHET_HUB_URL=https://hub.example.com\n")
			},
		},
		{
			"bad token", hub.URL, "enrollment failed: invalid hub response",
			func(w http.ResponseWriter, _ enrollRequest) {
				fmt.Fprintf(w, "WATCHET_HUB_URL=%s\nWATCHET_AGENT_TOKEN=wta_short\n", hub.URL)
			},
		},
		{"plain http to a public host", "http://hub.example.com", "invalid hub URL", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub.mu.Lock()
			hub.requests = nil
			hub.mu.Unlock()
			hub.reply = tc.reply
			output, err := f.run("--hub", tc.hub, "--enroll", fixtureCode)
			if err == nil || !strings.Contains(output, tc.want) {
				t.Fatalf("got %v %s", err, output)
			}
			if got := hub.seen(); tc.reply != nil && got != "/api/watchet/agent/enroll" || tc.reply == nil && got != "" {
				t.Fatalf("requests: %s", got)
			}
			f.missing("etc/watchet-agent/agent.env")
			f.missing("usr/local/bin/watchet-agent")
		})
	}
}

// A pipe into sh runs each command as it arrives: a cut-off download must run nothing at all.
func TestS1_INS_2_TruncatedScriptRunsNothing(t *testing.T) {
	script, err := Render("https://example.com", "1.2.3", fixtureChecksums())
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "calls.log")
	for _, tool := range []string{
		"id", "uname", "systemctl", "curl", "mktemp", "rm", "mv", "install", "getent", "groupadd",
		"useradd", "usermod", "userdel", "groupdel", "sha256sum", "bzip2", "cat", "tr", "grep", "watchet-agent",
	} {
		putInstallFixture(t, filepath.Join(bin, tool), "#!/bin/sh\nprintf '%s\\n' \"${0##*/} $*\" >>"+log+"\n", 0o700)
	}
	for end := range len(script) {
		if script[end] != '\n' || end == len(script)-1 {
			continue
		}
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-s", "--", "--hub", "https://example.com", "--enroll", fixtureCode)
		cmd.Env = []string{"PATH=" + bin}
		cmd.Stdin = strings.NewReader(string(script[:end+1]))
		_, _ = cmd.CombinedOutput()
		if calls, err := os.ReadFile(log); err == nil {
			t.Fatalf("a script cut after byte %d ran: %s", end+1, calls)
		}
	}
}

func TestS1_INS_7_UninstallRemovesRestic(t *testing.T) {
	hub := newFakeHub(t, "")
	f := newScriptFixture(t, hub.Server, "")
	if err := os.MkdirAll(filepath.Join(f.root, "usr/local/lib/watchet-agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	putInstallFixture(t, filepath.Join(f.root, "usr/local/lib/watchet-agent/restic"), "", 0o700)
	if output, err := f.run("--uninstall"); err != nil {
		t.Fatalf("uninstall: %v %s", err, output)
	}
	f.missing("usr/local/lib/watchet-agent")
}
