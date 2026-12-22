//go:build egresstest

package api_test

import (
	"context"
	"net/netip"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// namedTargets resolves a public and a private site target. The public one is only ever refused in these tests, so
// nothing leaves the machine.
type namedTargets struct{}

func (namedTargets) Name() string                { return "named_targets" }
func (namedTargets) Start(context.Context) error { return nil }
func (namedTargets) Stop(context.Context) error  { return nil }

func (namedTargets) Register(a *app.App, _ *httpx.Router) error {
	egress.SetTestHooks(a.Egress, egress.TestHooks{Hosts: map[string][]netip.Addr{
		"public.test": {netip.MustParseAddr("1.1.1.1")}, "private.test": {netip.MustParseAddr("10.0.0.5")},
	}})
	return nil
}

// TestS2_RUN_7_UnknownHubAddressesDoNotCount: a hub that cannot resolve its own name refuses every public target.
// Those checks change nothing, a private target still goes down, and the alert about it waits for a retry.
func TestS2_RUN_7_UnknownHubAddressesDoNotCount(t *testing.T) {
	// The label is too long for DNS, so the lookup of the hub's name fails without a query.
	unresolvable := "https://" + strings.Repeat("a", 64) + ".test"
	f := newScenario(t, apptest.WithModules(namedTargets{}), apptest.WithEnv(map[string]string{"WATCHET_MACHINE_URL": unresolvable}))
	expect(t, f.seed.Dev.Do("POST", strings.TrimSuffix(f.root, "/sites")+"/channels", map[string]any{
		"name": "Hook", "type": "webhook", "config": map[string]any{"url": "https://public.test/hook"},
	}), 201, "")
	public, private := f.create(t, "https://public.test/"), f.create(t, "https://private.test/")
	f.advance(t, 200, func() bool {
		return f.status(t, private.ID) == "down" &&
			len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=?", public.ID)) >= 3
	})
	if got := f.lastError(t, private.ID); got != "egress: address not allowed" {
		t.Fatalf("private target: %q", got)
	}
	counted := f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=? AND (trigger<>3 OR error<>'egress: hub addresses unknown')", public.ID)
	if len(counted) != 0 || f.status(t, public.ID) != "unknown" || f.incidents(t, public.ID, "open") != 0 {
		t.Fatalf("status %s, error %q, %d counted checks", f.status(t, public.ID), f.lastError(t, public.ID), len(counted))
	}
	f.advance(t, 60, func() bool {
		return len(f.h.Read(t, "SELECT 1 FROM notifications_log WHERE attempts>0")) != 0
	})
	rows := f.h.Read(t, "SELECT state, error FROM notifications_log")
	if len(rows) != 1 || rows[0]["state"] != "pending" || rows[0]["error"] != "webhook: egress: hub addresses unknown" {
		t.Fatalf("delivery = %+v", rows)
	}
}
