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

const (
	requestFailed   = "http: request failed"
	headersTooLarge = "http: response headers too large"
)

func normalize(err error) string {
	var (
		authority  x509.UnknownAuthorityError
		cert       x509.CertificateInvalidError
		host       x509.HostnameError
		validation *tls.CertificateVerificationError
		record     tls.RecordHeaderError
		alert      tls.AlertError
	)
	if text, ok := lookupFailure(err); ok {
		return text
	}
	switch {
	case errors.As(err, &authority):
		return "tls: unknown authority"
	case errors.As(err, &cert) && cert.Reason == x509.Expired:
		return "tls: certificate expired or not yet valid"
	case errors.As(err, &host):
		return "tls: hostname mismatch"
	case errors.As(err, &validation), errors.As(err, &cert), errors.As(err, &record), errors.As(err, &alert), tlsFailure(err):
		return "tls: handshake failed"
	case errors.Is(err, egress.ErrHeadersTooLarge):
		return headersTooLarge
	}
	if text, ok := connectFailure(err); ok {
		return text
	}
	return requestFailed
}

// rawError gives a TCP or ping failure one of the classes of S11-ERR-1, never an OS or target text.
func rawError(ctx context.Context, err error, fallback string) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout"
	}
	if text, ok := lookupFailure(err); ok {
		return text
	}
	if text, ok := connectFailure(err); ok {
		return text
	}
	return fallback
}

// lookupFailure covers a timeout, an egress refusal and a DNS failure.
func lookupFailure(err error) (string, bool) {
	var (
		netErr net.Error
		dns    *net.DNSError
	)
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout", true
	case errors.Is(err, egress.ErrNotAllowed):
		return egress.ErrNotAllowed.Error(), true
	case errors.Is(err, egress.ErrAddressesUnknown):
		return AddressesUnknown, true
	case errors.As(err, &dns) && dns.IsNotFound:
		return "dns: no such host", true
	case errors.As(err, &dns):
		return "dns: lookup failed", true
	}
	return "", false
}

func connectFailure(err error) (string, bool) {
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connect: refused", true
	case errors.Is(err, syscall.ECONNRESET):
		return "connect: reset", true
	case unreachable(err):
		return "connect: unreachable", true
	}
	return "", false
}

// unreachable is a missing route or an ICMP unreachable reported for the target.
func unreachable(err error) bool {
	return errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EHOSTDOWN) || errors.Is(err, syscall.ENETDOWN)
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
