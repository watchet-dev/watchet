package probe

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

type inspectionFixture struct {
	state *tls.ConnectionState
	roots *x509.CertPool
}

func (f inspectionFixture) RootCAs() *x509.CertPool { return f.roots }

func (f inspectionFixture) InspectTLS(context.Context, string, string, int) (*tls.ConnectionState, error) {
	return f.state, nil
}

func TestS2_TLS_1_S2_TLS_2_S2_TLS_3_CertificateVerification(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(template, parent *x509.Certificate) *x509.Certificate {
		t.Helper()
		der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return cert
	}
	rootTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{Organization: []string{"Fixture authority"}},
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: now.Add(-48 * time.Hour), NotAfter: now.Add(48 * time.Hour),
	}
	root := sign(rootTemplate, rootTemplate)
	roots := x509.NewCertPool()
	roots.AddCert(root)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: strings.Repeat("é", 101)},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), DNSNames: []string{"site.test"},
	}
	for n := range 100 {
		template.DNSNames = append(template.DNSNames, fmt.Sprintf("%d.%s.test", n, strings.Repeat("a", 240)))
	}
	leaf := sign(template, root)
	for _, item := range []struct {
		name, host      string
		when            time.Time
		trust           *x509.CertPool
		cert            *x509.Certificate
		chain, hostname bool
	}{
		{"valid", "site.test", now, roots, leaf, true, true},
		{"wrong host", "other.test", now, roots, leaf, true, false},
		{"expired", "site.test", now.Add(2 * time.Hour), roots, leaf, false, true},
		{"future", "site.test", now.Add(-2 * time.Hour), roots, leaf, false, true},
		{"self signed", "site.test", now, roots, sign(template, template), false, true},
	} {
		t.Run(item.name, func(t *testing.T) {
			client := inspectionFixture{state: &tls.ConnectionState{PeerCertificates: []*x509.Certificate{item.cert}}, roots: item.trust}
			result := NewTLS(clock.NewFake(item.when), client).Check(t.Context(), "one", item.host, 443)
			if !result.Connected || result.ChainValid != item.chain || result.HostnameOK != item.hostname || result.CheckedMS != item.when.UnixMilli() {
				t.Fatalf("wrong verification: %+v", result)
			}
			encoded, err := json.Marshal(result.SANs)
			if err != nil || len(encoded) > 4096 || len(result.SANs) > 100 || result.SANs[0] != "site.test" ||
				len(result.Subject) != 200 || result.Serial != "2" || (item.cert == leaf && result.Issuer != "Fixture authority") {
				t.Fatalf("wrong certificate projection: %d SAN bytes, issuer %q, subject length %d, serial %q", len(encoded), result.Issuer, len(result.Subject), result.Serial)
			}
		})
	}
}
