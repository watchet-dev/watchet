package email

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/smtp"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// Network is how the hub reaches its SMTP server: the hub's dialer and the system roots unless a test replaces
// them.
type Network struct {
	Dial  func(ctx context.Context, network, address string) (net.Conn, error)
	Roots *x509.CertPool
}

// Server is the hub's SMTP server with its password opened.
type Server struct {
	Host, Security, User, Password, From string
	Port                                 int
}

// SMTPError is an error answer of the server; a 5xx one is permanent (S15-MAIL-3).
type SMTPError struct {
	Code int
	Text string
}

func (e *SMTPError) Error() string { return "email: " + strconv.Itoa(e.Code) + " " + e.Text }

// Permanent marks an answer a retry cannot change.
func (e *SMTPError) Permanent() bool { return e.Code >= 500 }

// failure turns a client error into an email error without the password or the user.
func (s Server) failure(err error) error {
	var answer *textproto.Error
	if errors.As(err, &answer) {
		return &SMTPError{Code: answer.Code, Text: s.clean(oneLine(answer.Msg))}
	}
	var own *SMTPError
	if errors.As(err, &own) {
		return own
	}
	message := s.clean(err.Error())
	if !strings.HasPrefix(message, "email: ") {
		message = "email: " + message
	}
	return &transportError{message: message, cause: err}
}

func (s Server) clean(text string) string {
	var pairs []string
	for _, secret := range []string{s.Password, s.User} {
		if secret != "" {
			pairs = append(pairs, secret, "***")
		}
	}
	if len(pairs) == 0 {
		return text
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

type transportError struct {
	message string
	cause   error
}

func (e *transportError) Error() string { return e.message }
func (e *transportError) Unwrap() error { return e.cause }

// deliver runs one SMTP session that sends msg to every recipient the server accepts (S15-MAIL-2,
// S15-MAIL-3). It returns how many it accepted.
func (s Server) deliver(ctx context.Context, n Network, to []string, msg []byte) (int, error) {
	accepted, err := s.session(ctx, n, to, msg)
	if err != nil {
		return 0, s.failure(err)
	}
	return accepted, nil
}

// sessionBudget bounds one SMTP session in real time, like a socket deadline; the sender's own timeout ends it
// sooner by cancelling ctx. A deadline from ctx would follow a test's fake clock, which can stand in the past.
const sessionBudget = 30 * time.Second

func (s Server) session(ctx context.Context, n Network, to []string, msg []byte) (int, error) {
	dialCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stopDial := context.AfterFunc(ctx, cancel)
	conn, err := n.Dial(dialCtx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	stopDial()
	cancel()
	if err != nil {
		return 0, err
	}
	// The SMTP client has no context: the connection's deadline and a close on cancel bound the session.
	_ = conn.SetDeadline(clock.Real().Now().Add(sessionBudget))
	raw := conn
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	config := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12, RootCAs: n.Roots}
	if s.Security == "tls" {
		secure := tls.Client(conn, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return 0, err
		}
		conn = secure
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		_ = conn.Close()
		return 0, err
	}
	defer c.Close()
	// Strict servers refuse the default "localhost"; the sender's domain names this hub well enough.
	if _, domain, ok := strings.Cut(s.From, "@"); ok && domain != "" {
		if err := c.Hello(domain); err != nil {
			return 0, err
		}
	}
	if s.Security != "tls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return 0, errors.New("email: the server does not offer STARTTLS")
		}
		if err := c.StartTLS(config); err != nil {
			return 0, err
		}
	}
	if s.User != "" {
		if err := s.authenticate(c); err != nil {
			return 0, err
		}
	}
	if err := c.Mail(s.From); err != nil {
		return 0, err
	}
	accepted := 0
	var refused error
	for _, address := range to {
		err := c.Rcpt(address)
		var answer *textproto.Error
		switch {
		case err == nil:
			accepted++
		case !errors.As(err, &answer):
			return 0, err
		case refused == nil:
			refused = err
		}
	}
	if accepted == 0 {
		return 0, refused
	}
	w, err := c.Data()
	if err != nil {
		return 0, err
	}
	if _, err := w.Write(msg); err != nil {
		return 0, err
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	_ = c.Quit()
	return accepted, nil
}

// authenticate uses AUTH PLAIN, else AUTH LOGIN; both only over TLS, which every session has by then.
func (s Server) authenticate(c *smtp.Client) error {
	ok, mechanisms := c.Extension("AUTH")
	if !ok {
		return errors.New("email: the server offers no authentication")
	}
	offered := strings.Fields(strings.ToUpper(mechanisms))
	switch {
	case slices.Contains(offered, "PLAIN"):
		return c.Auth(smtp.PlainAuth("", s.User, s.Password, s.Host))
	case slices.Contains(offered, "LOGIN"):
		return c.Auth(loginAuth{user: s.User, password: s.Password})
	default:
		return errors.New("email: the server offers neither AUTH PLAIN nor AUTH LOGIN")
	}
}

type loginAuth struct{ user, password string }

func (a loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("email: refusing to send the password without TLS")
	}
	return "LOGIN", nil, nil
}

func (a loginAuth) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch prompt := strings.ToLower(string(challenge)); {
	case strings.Contains(prompt, "user"):
		return []byte(a.user), nil
	case strings.Contains(prompt, "pass"):
		return []byte(a.password), nil
	default:
		return nil, errors.New("email: unexpected AUTH LOGIN prompt")
	}
}
