package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
)

// TLSResult describes the leaf certificate and connection outcome.
type TLSResult struct {
	CheckedMS               int64
	Connected               bool
	Error                   string
	Issuer, Subject, Serial string
	SANs                    []string
	NotBefore, NotAfter     time.Time
	ChainValid, HostnameOK  bool
}

type tlsInspector interface {
	InspectTLS(context.Context, string, string, int) (*tls.ConnectionState, error)
	RootCAs() *x509.CertPool
}

// TLS checks a certificate over the workspace's guarded egress connection.
type TLS struct {
	clock   clock.Clock
	clients tlsInspector
}

// NewTLS uses the supplied workspace client and certificate verification clock.
func NewTLS(c clock.Clock, clients tlsInspector) *TLS {
	return &TLS{clock: c, clients: clients}
}

// Check performs one TLS handshake, then verifies trust and hostname independently.
func (p *TLS) Check(ctx context.Context, workspaceID, host string, port int) TLSResult {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	state, err := p.clients.InspectTLS(ctx, workspaceID, host, port)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	now := p.clock.Now()
	result := TLSResult{CheckedMS: now.UnixMilli()}
	if err != nil {
		result.Error = normalize(err)
		if result.Error == requestFailed {
			result.Error = "tls: handshake failed"
		}
		return result
	}
	if len(state.PeerCertificates) == 0 {
		result.Error = "tls: no peer certificate"
		return result
	}
	leaf := state.PeerCertificates[0]
	intermediates := x509.NewCertPool()
	for _, cert := range state.PeerCertificates[1:] {
		intermediates.AddCert(cert)
	}
	_, err = leaf.Verify(x509.VerifyOptions{Roots: p.clients.RootCAs(), Intermediates: intermediates, CurrentTime: now})
	result.Connected = true
	result.ChainValid = err == nil
	result.HostnameOK = leaf.VerifyHostname(host) == nil
	result.NotBefore, result.NotAfter = leaf.NotBefore, leaf.NotAfter
	result.Issuer, result.Subject = certificateName(leaf.Issuer), certificateName(leaf.Subject)
	result.Serial = boundedUTF8(leaf.SerialNumber.Text(16), 128)
	result.SANs = certificateSANs(leaf)
	return result
}

func certificateName(name pkix.Name) string {
	value := name.CommonName
	if value == "" && len(name.Organization) > 0 {
		value = name.Organization[0]
	}
	if value == "" {
		value = name.String()
	}
	return boundedUTF8(value, 200)
}

func certificateSANs(c *x509.Certificate) []string {
	names := slices.Clone(c.DNSNames)
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	names = append(names, c.EmailAddresses...)
	for _, uri := range c.URIs {
		names = append(names, uri.String())
	}
	names = names[:min(len(names), 100)]
	for i, name := range names {
		names[i] = boundedUTF8(name, 253)
	}
	for len(names) > 0 {
		encoded, _ := json.Marshal(names)
		if len(encoded) <= 4096 {
			break
		}
		names = names[:len(names)-1]
	}
	return names
}

func boundedUTF8(value string, limit int) string {
	value = value[:min(len(value), limit)]
	for !utf8.ValidString(value) && value != "" {
		value = value[:len(value)-1]
	}
	return value
}
