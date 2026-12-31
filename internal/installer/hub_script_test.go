package installer

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/watchet-dev/watchet/internal/agent/release"
)

// hubFixture runs the rendered install-hub.sh without a terminal, answers on standard input. Its tools are stubs
// that answer from files in fx, the real text tools linked into bin; docker logs its arguments to fx/docker.log
// and keeps the hub's state (running, users) in fx.
type hubFixture struct {
	t                    *testing.T
	root, home, fx, path string
	env                  []string
}

const (
	hubAddresses = "1: lo    inet 127.0.0.1/8 scope host lo\n" +
		"2: eth0    inet 192.168.1.10/24 brd 192.168.1.255 scope global dynamic eth0\n" +
		"2: eth0    inet6 fe80::1/64 scope link\n" +
		"3: eth1    inet 198.51.100.4/24 scope global eth1\n" +
		"4: tailscale0    inet 100.101.102.103/32 scope global tailscale0\n" +
		"5: docker0    inet 172.17.0.1/16 brd 172.17.255.255 scope global docker0\n" +
		"6: br-0a1b2c3d4e5f    inet 172.18.0.1/16 scope global br-0a1b2c3d4e5f\n" +
		"7: br-lan    inet 192.168.8.1/24 scope global br-lan\n"
	hubRoutes   = "default via 192.168.1.1 dev eth0\n192.168.1.0/24 dev eth0 proto kernel\n172.17.0.0/16 dev docker0\n"
	hubNetworks = "[\n    {\n        \"Name\": \"bridge\",\n        \"IPAM\": {\n            \"Config\": [\n" +
		"                {\n                    \"Subnet\": \"172.17.0.0/16\",\n                    \"Gateway\": \"172.17.0.1\"\n                }\n" +
		"            ]\n        }\n    }\n]\n"
	hubListening = "LISTEN 0 4096 0.0.0.0:22 0.0.0.0:*\nLISTEN 0 4096 [::]:22 [::]:*\nLISTEN 0 4096 127.0.0.53%lo:53 0.0.0.0:*\n"
	hubHosts     = "watchet.example.com 198.51.100.4\nelsewhere.example.com 203.0.113.7\npi.tail1234.ts.net 100.101.102.103\nvps.example.com 127.0.1.1\n"
	hubPassword  = "Gen3rated-Passw0rd"
	// hubForwarding is what `ip -6 netconf` prints on a machine that forwards IPv6 already.
	hubForwarding = "inet6 eth0 forwarding on mc_forwarding off\ninet6 all forwarding on mc_forwarding off\ninet6 default forwarding on mc_forwarding off\n"
)

func newHubFixture(t *testing.T) *hubFixture {
	t.Helper()
	root := t.TempDir()
	f := &hubFixture{t: t, root: root, home: filepath.Join(root, "home"), fx: filepath.Join(root, "fx"), path: filepath.Join(root, "install-hub.sh")}
	script, err := RenderHub(release.Repository, HubImage, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	putInstallFixture(t, f.path, string(script), 0o600)
	bin := filepath.Join(root, "bin")
	for _, dir := range []string{bin, f.home, f.fx, filepath.Join(root, "tmp")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"sed", "awk", "tr", "head", "tail", "cat", "ls", "mkdir", "chmod", "cp", "mv", "dirname", "mktemp", "rm", "sort", "grep"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	fx := f.fx
	stubs := map[string]string{
		"uname": `case "$1" in -s) echo Linux ;; -m) cat ` + fx + `/arch 2>/dev/null || echo x86_64 ;; esac`,
		"id":    `case "$1" in -u) cat ` + fx + `/uid 2>/dev/null || echo 1000 ;; -g) cat ` + fx + `/uid 2>/dev/null || echo 1000 ;; -un) echo tester ;; esac`,
		"ip":    `case "$*" in "-o addr show") cat ` + fx + `/addr ;; "-4 route show table all") [ ! -e ` + fx + `/routes-fail ] && cat ` + fx + `/routes ;; "-6 netconf") cat ` + fx + `/netconf ;; *) exit 1 ;; esac`,
		"ss":    `[ ! -e ` + fx + `/ss-fails ] && cat ` + fx + `/listen`,
		"getent": `if [ "$1" = passwd ]; then
    awk -F: -v name="$2" '$1 == name { print; found = 1 } END { exit found ? 0 : 2 }' ` + fx + `/passwd
    exit
fi
awk -v db="$1" -v name="$2" 'db == "hosts" { if ($2 == name) { print $2, $1; found = 1 }; next }
$1 == name && (db != "ahostsv4" || $2 !~ /:/) { print $2, "STREAM", name; found = 1 }
END { exit found ? 0 : 2 }' ` + fx + `/hosts`,
		"getconf": `cat ` + fx + `/longbit 2>/dev/null || echo 64`,
		"df":      `printf 'Filesystem 1024-blocks Used Available Capacity Mounted on\n%s 100 1 99 1%% /\n' "$(cat ` + fx + `/device 2>/dev/null || echo /dev/sda1)"`,
		"stat":    `cat ` + fx + `/fstype 2>/dev/null || echo ext2/ext3`,
		"curl":    `[ ! -e ` + fx + `/https-down ]`,
		"sleep":   `exit 0`,
		"chown":   `[ ! -e ` + fx + `/chown-fails ] && printf '%s\n' "$*" >>` + fx + `/chown.log`,
		"docker": `fx=` + fx + `
printf '%s\n' "$*" >>"$fx/docker.log"
cat >/dev/null
if [ -n "${COMPOSE_FILE:-}${COMPOSE_PROJECT_NAME:-}" ]; then echo 'the Compose environment reached docker' >&2; exit 1; fi
case "$*" in
    info)
        if [ -e "$fx/docker-info-error" ]; then cat "$fx/docker-info-error" >&2; exit 1; fi ;;
    "compose version") [ ! -e "$fx/no-compose" ] ;;
    "compose ls -a --format json")
        if [ -e "$fx/ls-fails" ]; then echo 'Cannot connect to the Docker daemon' >&2; exit 1; fi
        cat "$fx/projects.json" 2>/dev/null || echo '[]' ;;
    "network ls -q") echo n1 ;;
    "network inspect n1") [ ! -e "$fx/inspect-fails" ] && cat "$fx/networks.json" ;;
    "compose pull --quiet") [ ! -e "$fx/pull-fails" ] ;;
    "compose up -d --wait --wait-timeout 120")
        if [ -e "$fx/up-fails" ]; then echo 'container watchet-hub-watchet-1 is unhealthy' >&2; exit 1; fi
        : >"$fx/running"
        mkdir -p data
        : >>data/watchet.db
        [ -e data/encryption.key ] || echo "active key-$$" >data/encryption.key ;;
    "compose ps -q --status running watchet")
        if [ -e "$fx/ps-fails" ]; then echo 'Cannot connect to the Docker daemon' >&2; exit 1; fi
        [ ! -e "$fx/running" ] || echo c0ffee ;;
    "compose exec -T watchet /watchet user list"|"compose run --rm --no-deps -T watchet user list")
        if [ -e "$fx/list-fails" ]; then echo 'Error response from daemon: no such image' >&2; exit 1; fi
        cat "$fx/users" 2>/dev/null || true ;;
    "compose exec -T watchet /watchet user create-admin "*)
        if [ -e "$fx/refuse-admin" ]; then cat "$fx/refuse-admin" >&2; rm "$fx/refuse-admin"; exit 1; fi
        printf '%s\t%s\n' "$8" "${10}" >>"$fx/users"
        echo ` + hubPassword + ` ;;
    "compose logs"*) echo "logs: $*" ;;
    *) echo "unexpected docker $*" >&2; exit 1 ;;
esac`,
	}
	for name, body := range stubs {
		putInstallFixture(t, filepath.Join(bin, name), "#!/bin/sh\n"+body+"\n", 0o700)
	}
	for name, content := range map[string]string{
		"addr": hubAddresses, "routes": hubRoutes, "networks.json": hubNetworks, "listen": hubListening, "hosts": hubHosts,
	} {
		f.set(name, content)
	}
	f.env = []string{"PATH=" + bin, "HOME=" + f.home, "TMPDIR=" + filepath.Join(root, "tmp")}
	return f
}

func (f *hubFixture) set(name, content string) {
	f.t.Helper()
	putInstallFixture(f.t, filepath.Join(f.fx, name), content, 0o600)
}

func (f *hubFixture) unset(name string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.fx, name)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *hubFixture) removeTool(name string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.root, "bin", name)); err != nil {
		f.t.Fatal(err)
	}
}

// run starts the script in a new session, so it has no terminal and reads the answers from standard input.
func (f *hubFixture) run(answers ...string) (string, error) {
	f.t.Helper()
	cmd := exec.CommandContext(f.t.Context(), "/bin/sh", f.path)
	cmd.Dir = f.root
	cmd.Env = f.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if len(answers) > 0 {
		cmd.Stdin = strings.NewReader(strings.Join(answers, "\n") + "\n")
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (f *hubFixture) mustRun(answers ...string) string {
	f.t.Helper()
	out, err := f.run(answers...)
	if err != nil {
		f.t.Fatalf("install: %v\n%s", err, out)
	}
	return out
}

func (f *hubFixture) read(path string) string {
	f.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

func (f *hubFixture) docker() string {
	data, _ := os.ReadFile(filepath.Join(f.fx, "docker.log"))
	return string(data)
}

func (f *hubFixture) users() string {
	data, _ := os.ReadFile(filepath.Join(f.fx, "users"))
	return string(data)
}

func (f *hubFixture) dir() string { return filepath.Join(f.home, "watchet") }

// privateAnswers installs into the default directory on the first private address with the default port.
func privateAnswers() []string {
	return []string{"", "2", "", "", "you@example.com", "Your Name", ""}
}

func wantText(t *testing.T, out string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !strings.Contains(out, text) {
			t.Errorf("output lacks %q:\n%s", text, out)
		}
	}
}

func TestS13_REL_1_RenderHubGolden(t *testing.T) {
	rendered, err := RenderHub(release.Repository, HubImage, "1.2.3+test")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("WATCHET_RENDER_HUB_INSTALL"); path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, rendered, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/install-hub.sh.golden")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rendered, want) {
		t.Fatal("rendered script differs from the fixture")
	}
}

func TestS13_REL_1_InvalidRenderHasNoScript(t *testing.T) {
	for _, tc := range []struct{ repository, image, version string }{
		{"https://example.test';echo", HubImage, "1.2.3"},
		{"http://example.test", HubImage, "1.2.3"},
		{release.Repository, "ghcr.io/Watchet/hub", "1.2.3"},
		{release.Repository, "ghcr.io/watchet/hub';echo", "1.2.3"},
		{release.Repository, "", "1.2.3"},
		{release.Repository, HubImage, "1.2.3;echo"},
		{release.Repository, HubImage, ""},
	} {
		if script, err := RenderHub(tc.repository, tc.image, tc.version); err == nil || script != nil {
			t.Errorf("RenderHub(%q, %q, %q) gave a script", tc.repository, tc.image, tc.version)
		}
	}
}

func TestS13_RUN_1_NoTerminalStopsBeforeWriting(t *testing.T) {
	f := newHubFixture(t)
	out, err := f.run()
	if err == nil {
		t.Fatalf("an install without answers succeeded:\n%s", out)
	}
	wantText(t, out, "The installer asks questions: download it and run it in a terminal.")
	if _, err := os.Stat(f.dir()); !os.IsNotExist(err) {
		t.Fatal("the install directory was created")
	}
	if strings.Contains(f.docker(), "compose up") {
		t.Fatal("the hub was started")
	}
}

func TestS13_RUN_1_ExplainsDefaultsBeforeTheFirstQuestion(t *testing.T) {
	f := newHubFixture(t)
	out := f.mustRun(privateAnswers()...)
	hint := strings.Index(out, "Press Enter to accept the value in [brackets].")
	question := strings.Index(out, "Install directory [")
	if hint < 0 || hint > question {
		t.Fatalf("the hint about Enter is missing or comes after the first question:\n%s", out)
	}
}

func TestS13_RUN_2_MissingPrerequisitesStopBeforeQuestions(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		setup      func(f *hubFixture)
	}{
		{"32-bit Pi", "this one is armv7l. On a Raspberry Pi 3 or newer, install the 64-bit Raspberry Pi OS.", func(f *hubFixture) { f.set("arch", "armv7l\n") }},
		{"other arch", "this one is riscv64.", func(f *hubFixture) { f.set("arch", "riscv64\n") }},
		{"32-bit userland", "this one runs 32-bit programs on a 64-bit kernel. On a Raspberry Pi, install the 64-bit Raspberry Pi OS.", func(f *hubFixture) {
			f.set("arch", "aarch64\n")
			f.set("longbit", "32\n")
		}},
		{"no ss", "The installer needs the ss command", func(f *hubFixture) { f.removeTool("ss") }},
		{"no getconf", "The installer needs the getconf command", func(f *hubFixture) { f.removeTool("getconf") }},
		{"no docker", "Docker is not installed.", func(f *hubFixture) { f.removeTool("docker") }},
		{"no compose", "The Docker Compose plugin is missing.", func(f *hubFixture) { f.set("no-compose", "") }},
		{"no permission", "Run sudo usermod -aG docker tester", func(f *hubFixture) {
			f.set("docker-info-error", "permission denied while trying to connect to the Docker daemon socket\n")
		}},
		{"daemon down", "Docker is not running: Cannot connect to the Docker daemon", func(f *hubFixture) {
			f.set("docker-info-error", "Cannot connect to the Docker daemon at unix:///var/run/docker.sock.\nIs it running?\n")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHubFixture(t)
			tc.setup(f)
			out, err := f.run(privateAnswers()...)
			if err == nil {
				t.Fatalf("install succeeded:\n%s", out)
			}
			wantText(t, out, tc.want)
			if strings.Contains(out, "Install directory") {
				t.Fatalf("a question was asked:\n%s", out)
			}
			if _, err := os.Stat(f.dir()); !os.IsNotExist(err) {
				t.Fatal("the install directory was created")
			}
		})
	}
}

func TestS13_DIR_1_DirectoryIsAskedAgain(t *testing.T) {
	f := newHubFixture(t)
	if err := os.MkdirAll(filepath.Join(f.home, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	putInstallFixture(t, filepath.Join(f.home, "full", "notes.txt"), "mine", 0o600)
	putInstallFixture(t, filepath.Join(f.home, "afile"), "mine", 0o600)
	locked := filepath.Join(f.root, "locked")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	hidden := filepath.Join(f.home, "hidden")
	if err := os.Mkdir(hidden, 0o700); err != nil {
		t.Fatal(err)
	}
	putInstallFixture(t, filepath.Join(hidden, "compose.yaml"), "mine", 0o600)
	if err := os.Chmod(hidden, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(hidden, 0o700) })
	unsearchable := filepath.Join(f.root, "unsearchable")
	if err := os.Mkdir(unsearchable, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unsearchable, 0o700) })
	answers := []string{"~/full", "~/afile", "~/afile/sub", "~/missing/../full", "locked/sub", "~/hidden", "unsearchable/sub", "~/hub/"}
	if os.Getuid() == 0 {
		answers = []string{"~/full", "~/afile", "~/afile/sub", "~/missing/../full", "~/hub/"}
	}
	out := f.mustRun(append(answers, privateAnswers()[1:]...)...)
	wantText(t, out, "Install directory ["+f.dir()+"]: ", f.home+"/full is not empty.", `Enter the path without ".", ".." or "//" in it.`)
	if strings.Count(out, f.home+"/afile is a file.") != 2 {
		t.Fatalf("a path through a file was not refused:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(f.home, "missing")); !os.IsNotExist(err) {
		t.Fatal("a refused path was created")
	}
	if os.Getuid() != 0 {
		wantText(t, out, "This user cannot write to "+locked+".", "This user cannot read "+hidden+".",
			"This user cannot write to "+unsearchable+".")
		if err := os.Chmod(hidden, 0o700); err != nil {
			t.Fatal(err)
		}
		if f.read(filepath.Join(hidden, "compose.yaml")) != "mine" {
			t.Fatal("an unreadable directory was written to")
		}
	}
	if !strings.HasPrefix(f.read(filepath.Join(f.home, "hub", "compose.yaml")), "# Written by the Watchet hub installer 1.2.3.") {
		t.Fatal("compose.yaml is not in the chosen directory")
	}
	if f.read(filepath.Join(f.home, "full", "notes.txt")) != "mine" {
		t.Fatal("a refused directory was changed")
	}
}

func TestS13_DIR_2_SDCardAndNetworkDisksAskFirst(t *testing.T) {
	f := newHubFixture(t)
	f.set("device", "/dev/mmcblk0p2\n")
	out := f.mustRun(append([]string{"", "n", "", "y"}, privateAnswers()[1:]...)...)
	if strings.Count(out, f.home+" is on an SD card.") != 2 {
		t.Fatalf("the SD card warning was not shown twice:\n%s", out)
	}
	wantText(t, out, "Install there anyway? [y/N]: ")

	f = newHubFixture(t)
	f.set("fstype", "nfs\n")
	out = f.mustRun(append([]string{"", "y"}, privateAnswers()[1:]...)...)
	wantText(t, out, f.home+" is on a network file system (nfs).")
}

func TestS13_DIR_3_OneInstallerHubPerMachine(t *testing.T) {
	f := newHubFixture(t)
	f.set("projects.json", `[{"Name":"watchet-hubs","Status":"running(1)","ConfigFiles":"/srv/a/compose.yaml"},`+
		`{"Name":"watchet-hub","Status":"exited(1)","ConfigFiles":"/srv/hub/compose.yaml"}]`)
	out, err := f.run(privateAnswers()...)
	if err == nil {
		t.Fatalf("install succeeded:\n%s", out)
	}
	wantText(t, out, "This machine already has a hub from the installer: /srv/hub. Run the installer again with that directory")
	if strings.Contains(out, "How will you open the hub?") {
		t.Fatalf("a question followed:\n%s", out)
	}
	if _, err := os.Stat(f.dir()); !os.IsNotExist(err) {
		t.Fatal("the install directory was created")
	}

	f = newHubFixture(t)
	f.set("projects.json", `[{"Name":"watchet-hub","Status":"exited(1)","ConfigFiles":"`+f.dir()+`/compose.yaml"}]`)
	f.mustRun(privateAnswers()...)

	// A first run that stopped in one directory, then a hub installed in another: rerunning the first stops.
	f = newHubFixture(t)
	f.set("up-fails", "")
	if out, err := f.run(privateAnswers()...); err == nil {
		t.Fatalf("install succeeded:\n%s", out)
	}
	f.unset("up-fails")
	f.set("projects.json", `[{"Name":"watchet-hub","Status":"running(1)","ConfigFiles":"/srv/hub/compose.yaml"}]`)
	f.set("running", "")
	before := len(f.docker())
	out, err = f.run("", "you@example.com", "Your Name", "")
	if err == nil || !strings.Contains(out, "This machine already has a hub from the installer: /srv/hub.") || strings.Contains(out, "Admin email") ||
		strings.Contains(f.docker()[before:], "user list") {
		t.Fatalf("a rerun beside another hub went on: %v\n%s", err, out)
	}

	f = newHubFixture(t)
	f.set("projects.json", `[{"Name":"watchet-hub","Status":"running(1)","ConfigFiles":"/srv/a{b}/compose.yaml"}]`)
	out, err = f.run(privateAnswers()...)
	if err == nil || !strings.Contains(out, "This machine already has a hub from the installer: /srv/a{b}.") {
		t.Fatalf("a hub in a directory with braces was missed: %v\n%s", err, out)
	}

	f = newHubFixture(t)
	f.set("projects.json", `[{"Name":"watchet-hub","Status":"running(1)","ConfigFiles":""}]`)
	out, err = f.run(privateAnswers()...)
	if err == nil || !strings.Contains(out, "This machine already has a hub from the installer (the Compose project watchet-hub), but its directory is unknown") {
		t.Fatalf("a hub without a directory was missed: %v\n%s", err, out)
	}

	f = newHubFixture(t)
	f.set("ls-fails", "")
	out, err = f.run(privateAnswers()...)
	if err == nil || !strings.Contains(out, "Could not list the Docker Compose projects.") {
		t.Fatalf("a failed project lookup was taken for none: %v\n%s", err, out)
	}
}

func TestS13_ADR_1_S13_ADR_3_PrivateAddressIsCheckedAndBound(t *testing.T) {
	f := newHubFixture(t)
	f.set("listen", hubListening+"LISTEN 0 4096 100.101.102.103:8090 0.0.0.0:*\nLISTEN 0 4096 100.101.102.103%tailscale0:8092 0.0.0.0:*\n")
	out := f.mustRun("", "3", "2", "pi.local", "8.8.8.8", "192.168.1.99", "172.17.0.1", "fd00::1", "127.0.0.2", "x_y.ts.net", "7", "2",
		"", "0", "70000", "22", "8092", "8091", "you@example.com", "Your Name", "")
	wantText(t, out,
		"  1) 192.168.1.10 (eth0)\n  2) 100.101.102.103 (tailscale0)\n  3) pi.tail1234.ts.net (tailscale0)\n  4) 192.168.8.1 (br-lan)\nAddress of the hub",
		"not a name such as pi.local yet. Enter its IP address.",
		"8.8.8.8 is not a private address. A hub on a public address needs a domain and HTTPS: choose option 1.",
		"192.168.1.99 is not an address of this machine.",
		"172.17.0.1 is not an address of this machine.",
		"the installer does not support IPv6 addresses.",
		"Use 127.0.0.1 to open the hub on this machine only.",
		"Enter a *.ts.net name of letters, digits, dots and dashes.",
		"Choose a number from the list.",
		"Port 8090 is in use on 100.101.102.103. Choose another port.",
		"Enter a port from 1 to 65535.",
		"Port 22 is in use on 100.101.102.103.",
		"Port 8092 is in use on 100.101.102.103.",
		"Open      http://100.101.102.103:8091")
	if strings.Count(out, "Choose 1 or 2: ") != 2 || strings.Contains(out, "br-0a1b2c3d4e5f") || strings.Contains(out, "docker0") {
		t.Fatalf("mode question or address list:\n%s", out)
	}
	compose := f.read(filepath.Join(f.dir(), "compose.yaml"))
	wantText(t, compose, "WATCHET_PUBLIC_URL: http://100.101.102.103:8091\n", `ports: ["100.101.102.103:8091:8090"]`)
	if strings.Contains(compose, "caddy") || strings.Count(compose, "ports:") != 1 {
		t.Fatalf("compose.yaml publishes more than the hub's port:\n%s", compose)
	}
	if strings.Contains(out, "DHCP reservation") {
		t.Fatal("a Tailscale address got the router advice")
	}

	f = newHubFixture(t)
	out = f.mustRun("", "2", "PI.tail1234.ts.net", "", "you@example.com", "Your Name", "")
	wantText(t, out, "Open      http://pi.tail1234.ts.net:8090")
	wantText(t, f.read(filepath.Join(f.dir(), "compose.yaml")), `ports: ["100.101.102.103:8090:8090"]`)
}

func TestS13_RUN_3_PlainTextWhenOutputIsNotATerminal(t *testing.T) {
	f := newHubFixture(t)
	f.env = append(f.env, "TERM=xterm-256color")
	out := f.mustRun(privateAnswers()...)
	if strings.Contains(out, "\x1b") {
		t.Fatalf("escape codes in output that is not a terminal:\n%q", out)
	}
}

func TestS13_ADR_3_OffersTheTailscaleNameOfThisMachine(t *testing.T) {
	f := newHubFixture(t)
	out := f.mustRun("", "2", "3", "", "you@example.com", "Your Name", "")
	wantText(t, out, "  3) pi.tail1234.ts.net (tailscale0)\n", "Open      http://pi.tail1234.ts.net:8090")
	wantText(t, f.read(filepath.Join(f.dir(), "compose.yaml")), `ports: ["100.101.102.103:8090:8090"]`)

	f = newHubFixture(t)
	f.set("hosts", strings.ReplaceAll(hubHosts, "pi.tail1234.ts.net 100.101.102.103\n", ""))
	out = f.mustRun("", "2", "2", "", "you@example.com", "Your Name", "")
	wantText(t, out, "  2) 100.101.102.103 (tailscale0)\n  3) 192.168.8.1 (br-lan)\nAddress of the hub",
		"Open      http://100.101.102.103:8090")
}

func TestS13_ADR_2_DomainIsCheckedAndProxied(t *testing.T) {
	f := newHubFixture(t)
	f.set("networks.json", strings.Replace(hubNetworks, "172.17.0.0/16", "172.30.0.0/16", 1))
	f.set("routes", hubRoutes+"10.231.89.0/24 dev wg0 proto kernel\n0.0.0.0/1 via 10.8.0.1 dev tun0\n128.0.0.0/1 via 10.8.0.1 dev tun0\n")
	out := f.mustRun("", "1", "localhost", "203.0.113.7", "127.1", "bad_name.example.com", "missing.example.com",
		"elsewhere.example.com", "n", "WATCHET.example.com", "you@example.com", "Your Name", "")
	wantText(t, out,
		"Enter a full domain name, with a dot.",
		"Enter a domain name, not an IP address.",
		"Enter a domain name of letters, digits, dots and dashes.",
		"missing.example.com does not resolve.",
		"elsewhere.example.com points to 203.0.113.7, not to an address of this machine.",
		"Continue anyway? [y/N]: ",
		"Waiting for the HTTPS certificate of watchet.example.com...",
		"Open      https://watchet.example.com")
	if strings.Count(out, "Enter a domain name, not an IP address.") != 2 {
		t.Fatalf("203.0.113.7 and 127.1 were not both refused:\n%s", out)
	}
	compose := f.read(filepath.Join(f.dir(), "compose.yaml"))
	wantText(t, compose,
		"WATCHET_PUBLIC_URL: https://watchet.example.com\n      WATCHET_TRUSTED_PROXIES: 10.231.90.2\n",
		`ports: ["80:80", "443:443"]`, "ipv4_address: 10.231.90.2\n", "- subnet: 10.231.90.0/24\n          ip_range: 10.231.90.128/25\n")
	if strings.Count(compose, "ports:") != 1 {
		t.Fatalf("compose.yaml publishes the hub's port:\n%s", compose)
	}
	if got := f.read(filepath.Join(f.dir(), "Caddyfile")); got != "watchet.example.com {\n\tencode zstd gzip\n\treverse_proxy watchet:8090\n}\n" {
		t.Fatalf("Caddyfile:\n%s", got)
	}

	f = newHubFixture(t)
	out = f.mustRun("", "1", "elsewhere.example.com", "y", "you@example.com", "Your Name", "")
	wantText(t, out, "Open      https://elsewhere.example.com")
	wantText(t, f.read(filepath.Join(f.dir(), "compose.yaml")), "WATCHET_TRUSTED_PROXIES: 172.30.89.2\n")

	f = newHubFixture(t)
	f.set("routes", hubRoutes+"172.30.89.2 dev wg0 table 52\nblackhole 172.30.90.0/24 proto static\nlocal 172.30.91.7 dev lo table local\n")
	f.mustRun("", "1", "watchet.example.com", "you@example.com", "Your Name", "")
	wantText(t, f.read(filepath.Join(f.dir(), "compose.yaml")), "WATCHET_TRUSTED_PROXIES: 172.30.92.2\n")

	f = newHubFixture(t)
	out = f.mustRun("", "1", "vps.example.com", "you@example.com", "Your Name", "")
	if strings.Contains(out, "Continue anyway?") {
		t.Fatalf("a name /etc/hosts gives this machine was questioned:\n%s", out)
	}

	for _, tc := range []struct {
		name, want string
		setup      func(f *hubFixture)
	}{
		{"port 80 taken", "Port 80 is in use on this machine", func(f *hubFixture) {
			f.set("listen", hubListening+"LISTEN 0 511 *:80 *:*\n")
		}},
		{"no free network", "Every network the installer can use for the HTTPS proxy overlaps", func(f *hubFixture) {
			f.set("networks.json", strings.Replace(hubNetworks, "172.17.0.0/16", "172.30.0.0/16", 1))
			f.set("routes", hubRoutes+"10.231.0.0/16 dev wg0\n")
		}},
		{"networks unreadable", "Could not read the Docker networks.", func(f *hubFixture) { f.set("inspect-fails", "") }},
		{"routes unreadable", "Could not read the routes of this machine.", func(f *hubFixture) { f.set("routes-fail", "") }},
		{"ports unreadable", "Could not list the ports in use on this machine.", func(f *hubFixture) { f.set("ss-fails", "") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHubFixture(t)
			tc.setup(f)
			out, err := f.run("", "1", "watchet.example.com", "you@example.com", "Your Name", "")
			if err == nil {
				t.Fatalf("install succeeded:\n%s", out)
			}
			wantText(t, out, tc.want)
			if _, err := os.Stat(f.dir()); !os.IsNotExist(err) {
				t.Fatal("the install directory was created")
			}
		})
	}
}

func TestS13_ADM_1_AdminIsAskedAgain(t *testing.T) {
	f := newHubFixture(t)
	f.set("refuse-admin", "watchet: invalid email address\n")
	out := f.mustRun("", "2", "", "", "no-at", "a@b@c", "@example.com", "-x@example.com", "You@Example.com", "", "Your Name", "",
		"second@example.com", "Second")
	if strings.Count(out, "Enter an email address, such as you@example.com.") != 4 {
		t.Fatalf("bad emails were not refused:\n%s", out)
	}
	wantText(t, out, "Enter a name.", "Admin      you@example.com (Your Name)",
		"The hub refused the admin: watchet: invalid email address", "Email     second@example.com")
	if got := f.users(); got != "second@example.com\tSecond\n" {
		t.Fatalf("users: %q", got)
	}
}

func TestS13_INS_1_DeclinedSummaryWritesNothing(t *testing.T) {
	f := newHubFixture(t)
	answers := privateAnswers()
	answers[len(answers)-1] = "n"
	out := f.mustRun(answers...)
	wantText(t, out, "Ready to install:\n  Directory  "+f.dir()+"\n  Address    http://192.168.1.10:8090\n"+
		"  Admin      you@example.com (Your Name)\n  Image      ghcr.io/watchet-dev/watchet-hub:1.2.3\nInstall? [Y/n]: ",
		"Nothing was written.")
	if _, err := os.Stat(f.dir()); !os.IsNotExist(err) {
		t.Fatal("the install directory was created")
	}
	if strings.Contains(f.docker(), "compose up") {
		t.Fatal("the hub was started")
	}
}

func TestS13_INS_2_ComposeFile(t *testing.T) {
	f := newHubFixture(t)
	old := syscall.Umask(0o002)
	f.mustRun(privateAnswers()...)
	syscall.Umask(old)
	want := `# Written by the Watchet hub installer 1.2.3. Settings: https://github.com/watchet-dev/watchet/blob/v1.2.3/docs/configuration.md
name: watchet-hub
services:
  watchet:
    image: ghcr.io/watchet-dev/watchet-hub:1.2.3
    user: "1000:1000"
    restart: unless-stopped
    mem_limit: 200m
    read_only: true
    tmpfs: [/tmp]
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    logging: { driver: json-file, options: { max-size: 10m, max-file: "3" } }
    environment:
      WATCHET_PUBLIC_URL: http://192.168.1.10:8090
    ports: ["192.168.1.10:8090:8090"]
    volumes:
      - ./data:/data
`
	if got := f.read(filepath.Join(f.dir(), "compose.yaml")); got != want {
		t.Fatalf("compose.yaml:\n%s\nwant:\n%s", got, want)
	}
	if info, err := os.Stat(filepath.Join(f.dir(), "data")); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("data directory: %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(f.fx, "chown.log")); !os.IsNotExist(err) {
		t.Fatal("a non-root install changed owners")
	}

	for _, tc := range []struct {
		name  string
		env   []string
		user  string
		chown string
	}{
		{"sudo", []string{"SUDO_UID=1001", "SUDO_GID=1002", "SUDO_USER=tester"}, `user: "1001:1002"`, "-R 1001:1002 "},
		{"root", nil, `user: "65532:65532"`, "65532:65532 "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHubFixture(t)
			f.set("uid", "0\n")
			f.env = append(f.env, tc.env...)
			if tc.name == "sudo" {
				// sudo sets HOME to root's; the default directory stays in the invoking user's home.
				f.env = append(f.env, "HOME="+filepath.Join(f.root, "roothome"))
				f.set("passwd", "tester:x:1001:1002::"+f.home+":/bin/sh\n")
			}
			f.mustRun(privateAnswers()...)
			wantText(t, f.read(filepath.Join(f.dir(), "compose.yaml")), tc.user)
			want := tc.chown + f.dir() + "/data"
			if tc.name == "sudo" {
				dir, err := filepath.EvalSymlinks(f.dir())
				if err != nil {
					t.Fatal(err)
				}
				want = tc.chown + dir
			}
			if got := f.read(filepath.Join(f.fx, "chown.log")); got != want+"\n" {
				t.Fatalf("chown: %q, want %q", got, want)
			}
		})
	}
	t.Run("sudo into a link", func(t *testing.T) {
		f := newHubFixture(t)
		f.set("uid", "0\n")
		f.env = append(f.env, "SUDO_UID=1001", "SUDO_GID=1002")
		target := filepath.Join(f.home, "real")
		if err := os.Mkdir(target, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, f.dir()); err != nil {
			t.Fatal(err)
		}
		f.mustRun(privateAnswers()...)
		want, err := filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.read(filepath.Join(f.fx, "chown.log")); got != "-R 1001:1002 "+want+"\n" {
			t.Fatalf("chown: %q, want the directory the link points to, %q", got, want)
		}
	})
	t.Run("ownership fails", func(t *testing.T) {
		f := newHubFixture(t)
		f.set("uid", "0\n")
		f.set("chown-fails", "")
		if out, err := f.run(privateAnswers()...); err == nil {
			t.Fatalf("install succeeded:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(f.dir(), "compose.yaml")); !os.IsNotExist(err) {
			t.Fatal("compose.yaml marks an install whose owners were not set")
		}
	})
}

func TestS13_INS_3_StartFailures(t *testing.T) {
	f := newHubFixture(t)
	f.set("pull-fails", "")
	out, err := f.run(privateAnswers()...)
	if err == nil {
		t.Fatalf("install succeeded:\n%s", out)
	}
	wantText(t, out, "Could not download the images in compose.yaml (the hub's is ghcr.io/watchet-dev/watchet-hub:1.2.3). A new release may still be publishing its image")

	f = newHubFixture(t)
	f.set("up-fails", "")
	out, err = f.run(privateAnswers()...)
	if err == nil {
		t.Fatalf("install succeeded:\n%s", out)
	}
	wantText(t, out, "logs: compose logs --no-color --tail 30\n", "The hub did not start. Fix the cause and run the installer again.")
	if f.users() != "" {
		t.Fatal("an admin was created")
	}

	f = newHubFixture(t)
	f.set("https-down", "")
	out = f.mustRun("", "1", "watchet.example.com", "you@example.com", "Your Name", "")
	wantText(t, out, "logs: compose logs --no-color --tail 20 caddy",
		"https://watchet.example.com does not answer yet. Check that watchet.example.com points to this machine",
		"Password  "+hubPassword)

	f = newHubFixture(t)
	f.removeTool("curl")
	out = f.mustRun("", "1", "watchet.example.com", "you@example.com", "Your Name", "")
	wantText(t, out, "Without curl the installer cannot check HTTPS: open https://watchet.example.com in a browser", "Password  "+hubPassword)
}

func TestS13_INS_4_FinalReport(t *testing.T) {
	f := newHubFixture(t)
	f.env = append(f.env, "COMPOSE_FILE=/srv/other/compose.yaml", "COMPOSE_PROJECT_NAME=other")
	out := f.mustRun(privateAnswers()...)
	wantText(t, out, "The hub is running.\n\n  Open      http://192.168.1.10:8090\n  Email     you@example.com\n  Password  "+hubPassword+"\n",
		"\n  The password is shown only once: sign in and change it under Account.\n\n",
		"\nKeep a copy of the encryption key somewhere other than this machine:\n  "+f.dir()+"/data/encryption.key\n"+
			"  The hub's secrets are encrypted with it, and its backups cannot be used without it.\n\n",
		"\nReserve the address 192.168.1.10 for this machine:\n  set a DHCP reservation in your router, so that the address does not change.\n\n",
		"\nEveryday commands, run in "+f.dir()+":\n  https://github.com/watchet-dev/watchet/blob/v1.2.3/docs/install.md#everyday-commands\n")
	if got := f.users(); got != "you@example.com\tYour Name\n" {
		t.Fatalf("users: %q", got)
	}
}

// installState is what a rerun must leave as it was.
func (f *hubFixture) installState() string {
	return f.read(filepath.Join(f.dir(), "compose.yaml")) + "|" + f.read(filepath.Join(f.dir(), "data", "encryption.key")) + "|" + f.users()
}

func TestS13_RE_1_FinishedInstallIsLeftAlone(t *testing.T) {
	f := newHubFixture(t)
	f.mustRun(privateAnswers()...)
	state := f.installState()
	for _, running := range []bool{true, false} {
		if !running {
			f.unset("running")
		}
		before := len(f.docker())
		out := f.mustRun("")
		wantText(t, out, "The hub is already installed in "+f.dir()+": http://192.168.1.10:8090", "Nothing was changed.")
		calls := f.docker()[before:]
		list := "compose exec -T watchet /watchet user list"
		if !running {
			list = "compose run --rm --no-deps -T watchet user list"
		}
		if !strings.Contains(calls, list) || strings.Contains(calls, "compose up") || strings.Contains(calls, "create-admin") ||
			strings.Contains(calls, "pull") || strings.Contains(out, "Admin email") {
			t.Fatalf("rerun (running %v) called:\n%s\noutput:\n%s", running, calls, out)
		}
		if f.installState() != state {
			t.Fatal("a rerun changed the install")
		}
	}
	if os.Getuid() != 0 {
		// An install made as root leaves data/ that this user cannot search: the listing goes through the container.
		data := filepath.Join(f.dir(), "data")
		if err := os.Chmod(data, 0o600); err != nil {
			t.Fatal(err)
		}
		before := len(f.docker())
		out := f.mustRun("")
		if err := os.Chmod(data, 0o700); err != nil {
			t.Fatal(err)
		}
		wantText(t, out, "The hub is already installed")
		wantText(t, f.docker()[before:], "compose run --rm --no-deps -T watchet user list")
	}
	// A hub whose state cannot be read is not listed through a second container.
	f.set("running", "")
	f.set("ps-fails", "")
	before := len(f.docker())
	out, err := f.run("")
	if err == nil || !strings.Contains(out, "Could not list the hub's users in "+f.dir()+".") || strings.Contains(f.docker()[before:], "run --rm") {
		t.Fatalf("a failed state check went on: %v\n%s\n%s", err, out, f.docker()[before:])
	}
	f.unset("ps-fails")
	f.set("list-fails", "")
	out, err = f.run("")
	if err == nil || !strings.Contains(out, "Could not list the hub's users in "+f.dir()+".") || strings.Contains(out, "Admin email") {
		t.Fatalf("a failed listing was taken for an empty hub: %v\n%s", err, out)
	}
	if f.installState() != state {
		t.Fatal("a failed listing changed the install")
	}
}

func TestS13_RE_2_InterruptedInstallIsFinished(t *testing.T) {
	f := newHubFixture(t)
	f.set("up-fails", "")
	if out, err := f.run(privateAnswers()...); err == nil {
		t.Fatalf("install succeeded:\n%s", out)
	}
	compose := f.read(filepath.Join(f.dir(), "compose.yaml"))
	f.unset("up-fails")
	out := f.mustRun("", "you@example.com", "Your Name", "")
	wantText(t, out, "The hub in "+f.dir()+" has no admin yet: finishing the install.", "Address    http://192.168.1.10:8090",
		"Password  "+hubPassword, "Reserve the address 192.168.1.10")
	if strings.Contains(out, "How will you open the hub?") {
		t.Fatalf("the finished questions were asked again:\n%s", out)
	}
	if f.read(filepath.Join(f.dir(), "compose.yaml")) != compose {
		t.Fatal("compose.yaml was rewritten")
	}
	state := f.installState()
	wantText(t, f.mustRun(""), "The hub is already installed")
	if f.installState() != state || strings.Count(f.users(), "\n") != 1 {
		t.Fatalf("the second run changed the install: %q", f.users())
	}
}

func TestS13_INS_5_ProxyNetworkGetsIPv6WhereTheMachineForwardsIt(t *testing.T) {
	const note = "Visitors over IPv6:"
	domain := []string{"", "1", "watchet.example.com", "you@example.com", "Your Name", ""}
	compose := func(f *hubFixture) string { return f.read(filepath.Join(f.dir(), "compose.yaml")) }

	f := newHubFixture(t)
	f.set("netconf", hubForwarding)
	f.set("hosts", hubHosts+"watchet.example.com 2001:db8::4\n")
	if out := f.mustRun(domain...); strings.Contains(out, note) {
		t.Fatalf("the hub tells its visitors apart, and the installer says otherwise:\n%s", out)
	}
	written := compose(f)
	network := regexp.MustCompile(`TRUSTED_PROXIES: 172\.30\.89\.2,(fd[0-9a-f]{2}:[0-9a-f]{4}:[0-9a-f]{4})::2\n`).FindStringSubmatch(written)
	if network == nil {
		t.Fatalf("no trusted IPv6 address of Caddy:\n%s", written)
	}
	wantText(t, written, "ipv4_address: 172.30.89.2\n        ipv6_address: "+network[1]+"::2\n\nnetworks:\n  hub:\n    enable_ipv6: true\n    ipam:\n"+
		"      config:\n        - subnet: 172.30.89.0/24\n          ip_range: 172.30.89.128/25\n"+
		"        - subnet: "+network[1]+"::/64\n          ip_range: "+network[1]+"::1:0/112\n\nvolumes:\n")

	// Docker would turn forwarding on for the whole machine: the network stays as it is and the installer says so.
	for name, netconf := range map[string]string{
		"off":             strings.ReplaceAll(hubForwarding, "forwarding on", "forwarding off"),
		"on for new only": strings.Replace(hubForwarding, "all forwarding on", "all forwarding off", 1),
		"unknown":         "",
	} {
		t.Run(name, func(t *testing.T) {
			f := newHubFixture(t)
			f.set("netconf", netconf)
			f.set("hosts", hubHosts+"watchet.example.com 2001:db8::4\n")
			wantText(t, f.mustRun(domain...), note, "docs/install.md#visitors-over-ipv6")
			if got := compose(f); strings.Contains(got, "ipv6") || !strings.Contains(got, "WATCHET_TRUSTED_PROXIES: 172.30.89.2\n") {
				t.Fatalf("compose.yaml changes how the machine forwards IPv6:\n%s", got)
			}
		})
	}

	// An install that stopped halfway says it when it is finished.
	f = newHubFixture(t)
	f.set("hosts", hubHosts+"watchet.example.com 2001:db8::4\n")
	f.set("pull-fails", "")
	if out, err := f.run(domain...); err == nil {
		t.Fatalf("install succeeded:\n%s", out)
	}
	f.unset("pull-fails")
	wantText(t, f.mustRun("", "you@example.com", "Your Name", ""), note)

	// Without an IPv6 address of the domain nobody comes over IPv6.
	f = newHubFixture(t)
	if out := f.mustRun(domain...); strings.Contains(out, note) {
		t.Fatalf("a domain without IPv6 got the note:\n%s", out)
	}
}

func TestS13_RE_3_InstallThatNeverStartedTakesTheVersionOfTheScript(t *testing.T) {
	older := func(f *hubFixture, from string) string {
		path := filepath.Join(f.dir(), "compose.yaml")
		content := strings.ReplaceAll(strings.ReplaceAll(f.read(path), HubImage+":1.2.3", from), "installer 1.2.3.", "installer 1.1.0.")
		putInstallFixture(t, path, content, 0o640)
		if err := os.Chmod(path, 0o640); err != nil {
			t.Fatal(err)
		}
		return content
	}
	stopped := func() *hubFixture {
		f := newHubFixture(t)
		f.set("pull-fails", "")
		if out, err := f.run(privateAnswers()...); err == nil {
			t.Fatalf("install succeeded:\n%s", out)
		}
		f.unset("pull-fails")
		return f
	}
	finish := []string{"", "you@example.com", "Your Name", ""}

	f := stopped()
	want := f.read(filepath.Join(f.dir(), "compose.yaml"))
	before := older(f, HubImage+":1.1.0")
	wantText(t, f.mustRun("", "you@example.com", "Your Name", "n"), "Nothing was written.")
	if got := f.read(filepath.Join(f.dir(), "compose.yaml")); got != before {
		t.Fatalf("a refused install changed compose.yaml:\n%s", got)
	}
	wantText(t, f.mustRun(finish...), "Image      "+HubImage+":1.2.3", "Password  "+hubPassword)
	if got := f.read(filepath.Join(f.dir(), "compose.yaml")); got != want {
		t.Fatalf("compose.yaml of the finished install:\n%s\nwant:\n%s", got, want)
	}
	info, err := os.Stat(filepath.Join(f.dir(), "compose.yaml"))
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("compose.yaml: %v, %v", info.Mode(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(f.dir(), "*.tmp")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}

	for name, keep := range map[string]struct {
		image string
		setup func(data string)
	}{
		"a hub that has started": {HubImage + ":1.1.0", func(data string) {
			putInstallFixture(t, filepath.Join(data, "watchet.db"), "", 0o600)
		}},
		"an image from elsewhere": {"registry.example.com/hub:1.1.0", func(string) {}},
	} {
		t.Run(name, func(t *testing.T) {
			f := stopped()
			before := older(f, keep.image)
			keep.setup(filepath.Join(f.dir(), "data"))
			wantText(t, f.mustRun(finish...), "Image      "+keep.image)
			if got := f.read(filepath.Join(f.dir(), "compose.yaml")); got != before {
				t.Fatalf("compose.yaml was rewritten:\n%s", got)
			}
		})
	}
}
