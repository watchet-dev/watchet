//go:build egresstest

package apptest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// SiteHost maps to loopback in the tagged site fixtures.
const SiteHost = "site-target.test"

type siteTargets struct {
	ca     *x509.Certificate
	key    *ecdsa.PrivateKey
	serial atomic.Int64
}

func makeTargetCA(t *testing.T, fakeNow time.Time) *siteTargets {
	t.Helper()
	now := clock.Real().Now()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Sites fixture CA"},
		NotBefore: fakeNow.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(cert)
	if err != nil {
		t.Fatal(err)
	}
	return &siteTargets{ca: ca, key: key}
}

// WithSiteTargets installs a test CA and enables workspace-controlled loopback for probe fixtures.
func WithSiteTargets() Option {
	return func(h *Hub) {
		h.modules = append(h.modules, makeTargetCA(h.t, h.clock.Now()))
	}
}

func (*siteTargets) Name() string                { return "sites_fixture" }
func (*siteTargets) Start(context.Context) error { return nil }
func (*siteTargets) Stop(context.Context) error  { return nil }

func (s *siteTargets) Register(a *app.App, _ *httpx.Router) error {
	roots := x509.NewCertPool()
	roots.AddCert(s.ca)
	egress.SetTestHooks(a.Egress, egress.TestHooks{
		Loopback: true, Roots: roots,
		Hosts: map[string][]netip.Addr{SiteHost: {netip.MustParseAddr("127.0.0.1")}},
	})
	return nil
}

// SiteHTTP starts a plain target with the supplied request script.
func (h *Hub) SiteHTTP(handler http.Handler) string {
	s := httptest.NewServer(handler)
	h.t.Cleanup(s.Close)
	return "http://" + h.siteAddress(s)
}

// SiteTLS starts a trusted target with explicitly selected certificate dates and DNS names.
func (h *Hub) SiteTLS(handler http.Handler, from, until time.Time, names ...string) string {
	url, _ := h.RotatingSiteTLS(handler, from, until, names...)
	return url
}

// RotatingSiteTLS returns a target and a function to replace its certificate on the same socket.
func (h *Hub) RotatingSiteTLS(handler http.Handler, from, until time.Time, names ...string) (string, func(time.Time, time.Time, ...string)) {
	h.t.Helper()
	var current atomic.Pointer[tls.Certificate]
	rotate := func(from, until time.Time, names ...string) {
		current.Store(h.siteCertificate(from, until, names))
	}
	rotate(from, until, names...)
	server := httptest.NewUnstartedServer(handler)
	h.t.Cleanup(server.Close)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*current.Load()}}, nil
	}}
	server.StartTLS()
	return "https://" + h.siteAddress(server), rotate
}

func (h *Hub) siteCertificate(from, until time.Time, names []string) *tls.Certificate {
	h.t.Helper()
	var targets *siteTargets
	for _, m := range h.modules {
		if s, ok := m.(*siteTargets); ok {
			targets = s
			break
		}
	}
	if targets == nil {
		h.t.Fatal("WithSiteTargets is required")
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(targets.serial.Add(1) + 1), NotBefore: from, NotAfter: until, DNSNames: names,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		h.t.Fatal(err)
	}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, targets.ca, &key.PublicKey, targets.key)
	if err != nil {
		h.t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{cert}, PrivateKey: key}
}

func (h *Hub) siteAddress(s *httptest.Server) string {
	h.t.Helper()
	_, port, err := net.SplitHostPort(s.Listener.Addr().String())
	if err != nil {
		h.t.Fatal(err)
	}
	return net.JoinHostPort(SiteHost, port)
}
