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

	"github.com/watchet-dev/watchet/internal/agent/config"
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
	if server.TLS != nil {
		putInstallFixture(t, ca, certificatePEM(server), 0o600)
	}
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

func certificatePEM(server *httptest.Server) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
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
			h.mu.Lock()
			reply := h.reply
			h.mu.Unlock()
			reply(w, body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(h.Close)
	return h
}

// setReply changes the enrollment answer; the server reads it on its own goroutine.
func (h *fakeHub) setReply(reply func(w http.ResponseWriter, body enrollRequest)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reply = reply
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
	hub.setReply(func(w http.ResponseWriter, body enrollRequest) {
		if body.Code != fixtureCode || body.HubURL != hub.URL || body.Hostname != "x86_64" {
			t.Errorf("enrollment body: %+v", body)
		}
		fmt.Fprintf(w, "WATCHET_HUB_URL=%s\nWATCHET_AGENT_TOKEN=%s\n", hub.URL, fixtureToken)
	})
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

func TestS1_INS_8_PlainTextWhenOutputIsNotATerminal(t *testing.T) {
	const agent = "#!/bin/sh\nexit 0\n"
	hub := newFakeHub(t, agent)
	hub.setReply(func(w http.ResponseWriter, _ enrollRequest) {
		fmt.Fprintf(w, "WATCHET_HUB_URL=%s\nWATCHET_AGENT_TOKEN=%s\n", hub.URL, fixtureToken)
	})
	f := newScriptFixture(t, hub.Server, agent)
	f.env = append(f.env, "TERM=xterm-256color")
	output, err := f.run("--hub", hub.URL, "--enroll", fixtureCode, "--unknown")
	if err != nil || !strings.Contains(output, "warning: unknown flag ignored\n") ||
		!strings.Contains(output, "\n\nwatchet-agent test is running. The server shows up online in the hub once it connects.\n") {
		t.Fatalf("install: %v %s", err, output)
	}
	if strings.Contains(output, "\x1b") {
		t.Fatalf("escape codes in output that is not a terminal: %q", output)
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
			hub.setReply(tc.reply)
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

func TestS1_INS_7_UninstallKeepsRestic(t *testing.T) {
	hub := newFakeHub(t, "")
	f := newScriptFixture(t, hub.Server, "")
	if err := os.MkdirAll(filepath.Join(f.root, "usr/local/lib/watchet-agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	putInstallFixture(t, filepath.Join(f.root, "usr/local/lib/watchet-agent/restic"), "", 0o700)
	if output, err := f.run("--uninstall"); err != nil {
		t.Fatalf("uninstall: %v %s", err, output)
	}
	if _, err := os.Stat(filepath.Join(f.root, "usr/local/lib/watchet-agent/restic")); err != nil {
		t.Fatalf("restic removed: %v", err)
	}
}

const enrolledHint = "The server is enrolled: run the install command again without --enroll to finish."

func enrollReply(hub *fakeHub) func(w http.ResponseWriter, _ enrollRequest) {
	return func(w http.ResponseWriter, _ enrollRequest) {
		fmt.Fprintf(w, "WATCHET_HUB_URL=%s\nWATCHET_AGENT_TOKEN=%s\n", hub.URL, fixtureToken)
	}
}

func refuseUsedCode(w http.ResponseWriter, _ enrollRequest) {
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprint(w, "WATCHET_ERROR=enroll_invalid\n")
}

// A rerun with the spent code would only be refused, so a failure after enrollment says to drop --enroll.
func TestS1_INS_5_FailureAfterEnrollmentSaysRerunWithoutEnroll(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		replace    []string
	}{
		{"checksum mismatch", "agent checksum mismatch", nil},
		{"download refused", "404", []string{`/watchet-agent-$arch"`, `/missing-$arch"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := newFakeHub(t, "served agent")
			hub.setReply(enrollReply(hub))
			f := newScriptFixture(t, hub.Server, "expected agent", tc.replace...)
			output, err := f.run("--hub", hub.URL, "--enroll", fixtureCode)
			if err == nil || !strings.Contains(output, tc.want) || !strings.Contains(output, enrolledHint) {
				t.Fatalf("got %v %s", err, output)
			}
			hub.setReply(refuseUsedCode)
			if err := os.Remove(filepath.Join(f.root, "etc/watchet-agent/agent.env")); err != nil {
				t.Fatal(err)
			}
			if output, err := f.run("--hub", hub.URL, "--enroll", fixtureCode); err == nil || strings.Contains(output, enrolledHint) {
				t.Fatalf("a refused enrollment gave the hint: %v %s", err, output)
			}
		})
	}
}

func TestS1_INS_5_UsedCodeOnServerEnrolledAtThisHub(t *testing.T) {
	hub := newFakeHub(t, "")
	hub.setReply(refuseUsedCode)
	f := newScriptFixture(t, hub.Server, "")
	if err := os.MkdirAll(filepath.Join(f.root, "etc/watchet-agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	const already = "This server is already enrolled at this hub"
	for _, tc := range []struct {
		hub, want, unwanted string
	}{
		{hub.URL, already, "The enrollment code was already used"},
		{"https://hub.example.com", "The enrollment code was already used or has expired. If you did not use it, rotate the server's token in the hub.", already},
	} {
		putInstallFixture(t, filepath.Join(f.root, "etc/watchet-agent/agent.env"), "WATCHET_HUB_URL="+tc.hub+"\nWATCHET_AGENT_TOKEN="+fixtureToken+"\n", 0o600)
		output, err := f.run("--hub", hub.URL+"/", "--enroll", fixtureCode)
		if err == nil || !strings.Contains(output, tc.want) || strings.Contains(output, tc.unwanted) {
			t.Fatalf("enrolled at %s: %v %s", tc.hub, err, output)
		}
		if tc.hub == hub.URL && !strings.Contains(output, "run the install command again without --enroll") {
			t.Fatalf("no rerun advice: %s", output)
		}
	}
}

// The hub issues an install command only for a machine URL that ValidOrigin accepts; the script must accept every
// one of them, and the agent every origin the script accepts. The hub's 409 carries the URL, which the script
// names only when it accepts it.
func TestS8_INS_2_ScriptAcceptsEveryOriginTheHubIssues(t *testing.T) {
	hub := newFakeHub(t, "")
	f := newScriptFixture(t, hub.Server, "")
	for _, tc := range []struct {
		origin      string
		hub, script bool
	}{
		{"https://hub.example.com", true, true},
		{"https://hub_1.example.com:8443", true, true},
		{"https://[2001:db8::1]:8443", true, true},
		{"https://203.0.113.5", true, true},
		{"http://localhost:9090", true, true},
		{"http://hub_1.tail1234.ts.net", true, true},
		{"http://127.0.0.1", true, true},
		{"http://10.0.0.1:80", true, true},
		{"http://172.31.255.255", true, true},
		{"http://192.168.1.20:65535", true, true},
		{"http://100.64.0.1", true, true},
		{"http://100.127.0.1", true, true},
		{"http://[::1]:9090", true, true},
		{"http://[0:0:0:0:0:0:0:1]", true, true},
		{"http://[fd7a:115c:a1e0::1]", true, true},
		{"http://[fc00:0::1]", true, true},
		{"http://[::ffff:10.0.0.1]", false, false},
		{"http://[::ffff:a00:1]", false, false},
		{"https://[::ffff:10.0.0.1]", false, false},
		{"https://[64:ff9b::203.0.113.5]", false, false},
		{"http://[fc::1]", false, false},
		{"http://[fe80::1]", false, false},
		{"http://hub.example.com", false, false},
		{"http://203.0.113.5", false, false},
		{"http://10.1", false, false},
		{"http://10.0.0.256", false, false},
		{"http://100.128.0.1", false, false},
		{"http://a..ts.net", false, false},
		{"http://.ts.net", false, false},
		{"https://hub.example.com:0", false, false},
		{"https://hub.example.com:080", false, false},
		{"https://hub.example.com:65536", false, false},
		{"https://hub.example.com:", false, false},
		{"https://a:b:c", false, false},
		{"https://[2001:db8::1", false, false},
		{"https://[2001:db8:::1]", false, false},
		{"https://[1:2:3:4:5:6:7:8:9]", false, false},
		{"https://HUB.example.com", false, true},
	} {
		hub.setReply(func(w http.ResponseWriter, _ enrollRequest) {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprintf(w, "WATCHET_ERROR=hub_url_mismatch\nWATCHET_HUB_URL=%s\n", tc.origin)
		})
		output, err := f.run("--hub", hub.URL, "--enroll", fixtureCode)
		script := strings.Contains(output, "This hub enrolls agents at "+tc.origin+". ")
		if err == nil || script == strings.Contains(output, "HTTP 409 hub_url_mismatch") {
			t.Fatalf("%s: %v %s", tc.origin, err, output)
		}
		if ValidOrigin(tc.origin) != tc.hub || script != tc.script {
			t.Errorf("%s: hub %v, script %v", tc.origin, ValidOrigin(tc.origin), script)
		}
		if _, err := config.Origin(tc.origin); script && err != nil {
			t.Errorf("%s: the script accepts what the agent refuses: %v", tc.origin, err)
		}
	}
}

func TestS1_INS_2_S1_INS_5_CAFileTrustsTheHubAndStaysWithTheAgent(t *testing.T) {
	const agent = "#!/bin/sh\nexit 0\n"
	release := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/download/vtest/watchet-agent-amd64" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(agent))
	}))
	t.Cleanup(release.Close)
	hub := newFakeHub(t, "")
	hub.setReply(enrollReply(hub))
	f := newScriptFixture(t, release, agent)
	ca := filepath.Join(f.root, "hub-ca.pem")
	putInstallFixture(t, ca, certificatePEM(hub.Server), 0o600)
	if output, err := f.run("--hub", hub.URL, "--enroll", fixtureCode); err == nil || !strings.Contains(output, "cannot reach the hub") {
		t.Fatalf("an untrusted hub was reached: %v %s", err, output)
	}
	missing := filepath.Join(f.root, "missing.pem")
	if output, err := f.run("--hub", hub.URL, "--enroll", fixtureCode, "--ca-file", missing); err == nil || !strings.Contains(output, "cannot read the CA file") {
		t.Fatalf("missing CA file: %v %s", err, output)
	}
	if output, err := f.run("--hub", hub.URL, "--enroll", fixtureCode, "--ca-file", ca); err != nil {
		t.Fatalf("install: %v %s", err, output)
	}
	copied := filepath.Join(f.root, "etc/watchet-agent/ca.pem")
	if data, err := os.ReadFile(copied); err != nil || string(data) != certificatePEM(hub.Server) {
		t.Fatalf("CA file was not copied: %v", err)
	}
	written, err := os.ReadFile(filepath.Join(f.root, "etc/watchet-agent/agent.env"))
	want := "WATCHET_HUB_URL=" + hub.URL + "\nWATCHET_AGENT_TOKEN=" + fixtureToken + "\nWATCHET_AGENT_CA_FILE=" + copied + "\n"
	if err != nil || string(written) != want {
		t.Fatalf("agent.env: %v %q", err, written)
	}
	if output, err := f.run("--hub", hub.URL, "--ca-file", missing); err != nil || !strings.Contains(output, "--ca-file applies only with --enroll") {
		t.Fatalf("CA file without enrollment: %v %s", err, output)
	}
	if data, err := os.ReadFile(filepath.Join(f.root, "etc/watchet-agent/agent.env")); err != nil || string(data) != want {
		t.Fatalf("a rerun without --enroll changed agent.env: %v %q", err, data)
	}
}
