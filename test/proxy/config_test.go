//go:build proxytest

package proxy

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/agentdist"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

const deployment = "../../deploy/"

func TestS0_DEP_3_SplitMachineRoutes(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(deployment + "Caddyfile.split")
	if err != nil {
		t.Fatal(err)
	}
	_, machine, found := strings.Cut(string(source), "{$WATCHET_MACHINE_URL}")
	if !found {
		t.Fatal("missing machine site")
	}
	var paths []string
	for line := range strings.Lines(machine) {
		fields := strings.Fields(line)
		if len(fields) > 2 && fields[0] == "@machine" && fields[1] == "path" {
			paths = append(paths, fields[2:]...)
		}
	}
	router := httpx.NewRouter(httpx.RouterDeps{})
	// Stage 0 registers agent distribution as MachineHost. Health and
	// metrics are AnyHost and are excluded from the Caddy machine allowlist.
	agentdist.Register(router)
	routeParam := regexp.MustCompile(`\{[^}]+\}`)
	if len(router.Routes()) == 0 {
		t.Fatal("no agent distribution routes registered")
	}
	for _, route := range router.Routes() {
		if route.HostClass != httpx.MachineHost {
			t.Errorf("expected MachineHost for %s", route.Pattern)
			continue
		}
		_, pattern, _ := strings.Cut(route.Pattern, " ")
		target := routeParam.ReplaceAllString(pattern, "arm64")
		matched := false
		for _, rule := range paths {
			prefix, glob := strings.CutSuffix(rule, "*")
			matched = matched || target == rule || (glob && strings.HasPrefix(target, prefix))
		}
		if !matched {
			t.Errorf("machine matcher does not cover %s", route.Pattern)
		}
	}
	for _, denied := range []string{"/", "/api/watchet/me"} {
		for _, rule := range paths {
			prefix, glob := strings.CutSuffix(rule, "*")
			if denied == rule || (glob && strings.HasPrefix(denied, prefix)) {
				t.Errorf("machine matcher allows %s", denied)
			}
		}
	}
}

func TestS0_DEP_4_SystemdUnit(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(deployment + "watchet.service")
	if err != nil {
		t.Fatal(err)
	}
	directives := map[string]string{}
	section := ""
	for line := range strings.Lines(string(source)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section = line
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok && section == "[Service]" {
			if _, duplicate := directives[key]; duplicate {
				t.Errorf("duplicate service directive %s", key)
			}
			directives[key] = value
		}
	}
	for key, expected := range map[string]string{
		"User": "watchet", "Group": "watchet",
		"ExecStart":       "/usr/local/bin/watchet serve --http=127.0.0.1:8090 --dir=/var/lib/watchet",
		"EnvironmentFile": "-/etc/watchet/hub.env", "Restart": "always", "RestartSec": "2",
		"TimeoutStopSec": "15", "MemoryMax": "200M", "UMask": "0077", "NoNewPrivileges": "true",
		"ProtectSystem": "strict", "ReadWritePaths": "/var/lib/watchet", "ProtectHome": "true",
		"PrivateTmp": "true", "PrivateDevices": "true", "ProtectKernelTunables": "true",
		"ProtectKernelModules": "true", "ProtectControlGroups": "true",
		"RestrictAddressFamilies": "AF_INET AF_INET6 AF_UNIX", "RestrictNamespaces": "true",
		"LockPersonality": "true", "MemoryDenyWriteExecute": "true", "SystemCallArchitectures": "native",
		"CapabilityBoundingSet": "",
	} {
		if actual, found := directives[key]; !found || actual != expected {
			t.Errorf("%s = %q (present %t), want %q", key, actual, found, expected)
		}
	}
}
