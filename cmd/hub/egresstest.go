//go:build egresstest

package main

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/netip"
	"os"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/sites"
)

func init() { app.AddModule(egressTestModule{}) }

type egressTestModule struct{}

func (egressTestModule) Name() string { return "egress_test" }

func (egressTestModule) Register(a *app.App, _ *httpx.Router) error {
	hooks := egress.TestHooks{Loopback: os.Getenv("WATCHET_TEST_EGRESS_LOOPBACK") == "1"}
	if path := os.Getenv("WATCHET_TEST_ROOTS"); path != "" {
		pem, err := os.ReadFile(path) // #nosec G703 -- This tagged binary reads the operator-supplied test CA fixture.
		if err != nil {
			return errors.New("could not read egress test roots")
		}
		hooks.Roots = x509.NewCertPool()
		if !hooks.Roots.AppendCertsFromPEM(pem) {
			return errors.New("invalid egress test roots")
		}
	}
	if names := os.Getenv("WATCHET_TEST_HOSTS"); names != "" {
		hooks.Hosts = make(map[string][]netip.Addr)
		for entry := range strings.SplitSeq(names, ",") {
			host, raw, ok := strings.Cut(entry, "=")
			ip, err := netip.ParseAddr(raw)
			if !ok || host == "" || err != nil {
				return errors.New("invalid egress test host mapping")
			}
			hooks.Hosts[host] = append(hooks.Hosts[host], ip)
		}
	}
	egress.SetTestHooks(a.Egress, hooks)
	if os.Getenv("WATCHET_TEST_SITE_METRICS") == "1" {
		return a.RegisterMetrics(func(w io.Writer) { sites.TestMetrics(a.Sites, w) })
	}
	return nil
}

func (egressTestModule) Start(context.Context) error { return nil }
func (egressTestModule) Stop(context.Context) error  { return nil }
