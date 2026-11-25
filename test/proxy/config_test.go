//go:build proxytest

package proxy

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func TestS0_DEP_3_SplitMachineRoutes(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("Caddyfile.split")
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
	registry := new(proxyRegistry)
	apptest.New(t, apptest.WithModules(registry))
	routeParam := regexp.MustCompile(`\{[^}]+\}`)
	machineRoutes := 0
	for _, route := range registry.router.Routes() {
		if route.HostClass != httpx.MachineHost {
			continue
		}
		machineRoutes++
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
	if machineRoutes == 0 {
		t.Fatal("no MachineHost routes registered")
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

type proxyRegistry struct{ router *httpx.Router }

func (*proxyRegistry) Name() string { return "proxy_registry" }

func (m *proxyRegistry) Register(_ *app.App, r *httpx.Router) error {
	m.router = r
	return nil
}

func (*proxyRegistry) Start(context.Context) error { return nil }
func (*proxyRegistry) Stop(context.Context) error  { return nil }
