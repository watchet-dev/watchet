package email

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// FakeHost is the name the fake server's certificate is issued for.
const FakeHost = "smtp.test"

// Mail is one message the fake server accepted.
type Mail struct {
	// Hello is the name the client greeted with last.
	Hello      string
	From       string
	To         []string
	Data       string
	User, Pass string
}

// FakeSMTP is an SMTP server on a loopback listener with a certificate for FakeHost. Mode is "starttls", "tls"
// (implicit TLS) or "plain" (no STARTTLS offered); Auth lists the mechanisms offered after TLS.
type FakeSMTP struct {
	Network Network
	Mode    string
	Auth    []string
	// Refuse maps a recipient to the reply its RCPT gets; MailReply and AuthReply replace the success replies.
	Refuse               map[string]string
	MailReply, AuthReply string

	t      *testing.T
	ln     net.Listener
	config *tls.Config
	mu     sync.Mutex
	mails  []Mail
}

// NewFakeSMTP starts a server; its Network dials it for any address and trusts its certificate.
func NewFakeSMTP(t *testing.T, mode string, auth ...string) *FakeSMTP {
	t.Helper()
	ca, leaf := certificates(t, FakeHost)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	f := &FakeSMTP{
		Mode: mode, Auth: auth, Refuse: map[string]string{}, t: t, ln: ln,
		config: &tls.Config{Certificates: []tls.Certificate{leaf}, MinVersion: tls.VersionTLS12},
	}
	var dialer net.Dialer
	f.Network = Network{
		Roots: roots,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, ln.Addr().String())
		},
	}
	go f.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return f
}

// Mails returns the accepted messages.
func (f *FakeSMTP) Mails() []Mail {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Mail(nil), f.mails...)
}

func (f *FakeSMTP) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.session(conn)
	}
}

func (f *FakeSMTP) session(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(clock.Real().Now().Add(30 * time.Second))
	secure := false
	if f.Mode == "tls" {
		conn = tls.Server(conn, f.config)
		secure = true
	}
	tp := textproto.NewConn(conn)
	reply := func(lines ...string) bool { return tp.PrintfLine("%s", strings.Join(lines, "\r\n")) == nil }
	if !reply("220 " + FakeHost + " ESMTP") {
		return
	}
	var mail Mail
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			mail.Hello = arg
			lines := []string{"250-" + FakeHost}
			if f.Mode == "starttls" && !secure {
				lines = append(lines, "250-STARTTLS")
			}
			if secure && len(f.Auth) > 0 {
				lines = append(lines, "250-AUTH "+strings.Join(f.Auth, " "))
			}
			reply(append(lines, "250 8BITMIME")...)
		case "STARTTLS":
			reply("220 go ahead")
			conn = tls.Server(conn, f.config)
			tp = textproto.NewConn(conn)
			secure = true
		case "AUTH":
			if !f.authenticate(tp, arg, &mail) {
				return
			}
		case "MAIL":
			mail.From, mail.To = address(arg), nil
			reply(or(f.MailReply, "250 ok"))
		case "RCPT":
			to := address(arg)
			if refused := f.Refuse[to]; refused != "" {
				reply(refused)
				continue
			}
			mail.To = append(mail.To, to)
			reply("250 ok")
		case "DATA":
			reply("354 go ahead")
			data, err := io.ReadAll(tp.DotReader())
			if err != nil {
				return
			}
			mail.Data = string(data)
			f.mu.Lock()
			f.mails = append(f.mails, mail)
			f.mu.Unlock()
			reply("250 queued")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}

func (f *FakeSMTP) authenticate(tp *textproto.Conn, arg string, mail *Mail) bool {
	mechanism, initial, _ := strings.Cut(arg, " ")
	switch strings.ToUpper(mechanism) {
	case "PLAIN":
		raw, _ := base64.StdEncoding.DecodeString(initial)
		parts := strings.Split(string(raw), "\x00")
		if len(parts) == 3 {
			mail.User, mail.Pass = parts[1], parts[2]
		}
	case "LOGIN":
		for _, prompt := range []string{"Username:", "Password:"} {
			if tp.PrintfLine("334 %s", base64.StdEncoding.EncodeToString([]byte(prompt))) != nil {
				return false
			}
			line, err := tp.ReadLine()
			if err != nil {
				return false
			}
			value, _ := base64.StdEncoding.DecodeString(line)
			if prompt == "Username:" {
				mail.User = string(value)
			} else {
				mail.Pass = string(value)
			}
		}
	}
	return tp.PrintfLine("%s", or(f.AuthReply, "235 authenticated")) == nil
}

func address(arg string) string {
	_, rest, _ := strings.Cut(arg, "<")
	addr, _, _ := strings.Cut(rest, ">")
	return addr
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// certificates issues a CA and a leaf for host.
func certificates(t *testing.T, host string) (*x509.Certificate, tls.Certificate) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := clock.Real().Now()
	caTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake smtp ca"}, NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return ca, tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: key}
}
