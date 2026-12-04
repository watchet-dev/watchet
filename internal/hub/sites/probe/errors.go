package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/watchet-dev/watchet/internal/hub/egress"
)

const requestFailed = "http: request failed"

func normalize(err error) string {
	var (
		netErr     net.Error
		dns        *net.DNSError
		authority  x509.UnknownAuthorityError
		cert       x509.CertificateInvalidError
		host       x509.HostnameError
		validation *tls.CertificateVerificationError
		record     tls.RecordHeaderError
		alert      tls.AlertError
	)
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.Is(err, egress.ErrNotAllowed):
		return egress.ErrNotAllowed.Error()
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return "dns: no such host"
		}
		return "dns: lookup failed"
	case errors.As(err, &authority):
		return "tls: unknown authority"
	case errors.As(err, &cert) && cert.Reason == x509.Expired:
		return "tls: certificate expired or not yet valid"
	case errors.As(err, &host):
		return "tls: hostname mismatch"
	case errors.As(err, &validation), errors.As(err, &cert), errors.As(err, &record), errors.As(err, &alert), tlsFailure(err):
		return "tls: handshake failed"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connect: refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connect: reset"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "connect: unreachable"
	default:
		return requestFailed
	}
}

func tlsFailure(err error) bool {
	for err != nil {
		if msg := err.Error(); strings.HasPrefix(msg, "tls: ") || strings.HasPrefix(msg, "remote error: tls: ") {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}
