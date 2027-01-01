// Package conn runs the agent's WebSocket link.
package conn

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/agent/spool"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

type Client struct {
	Socket, Token string
	HTTP          *http.Client
	Clock         clock.Clock
	Hello         proto.Hello
	Modules       *module.Registry

	Spool   *spool.Spool
	Ready   func()
	Receive func(context.Context, proto.Envelope) bool
	Sent    func(proto.Envelope)

	mu       sync.Mutex
	protocol atomic.Int64
	serverID atomic.Pointer[string]
	welcomes atomic.Uint64
	onlineMu sync.Mutex
	online   *Session
	changed  chan struct{}
}

type Session struct {
	socket   *websocket.Conn
	protocol int
	sent     func(proto.Envelope)
	seq      uint64
	offline  chan struct{}
	retired  sync.Once
	replyMu  sync.Mutex
	replies  map[string]chan error
	resends  map[string]*resend // guarded by replyMu
}

func (s *Session) Send(ctx context.Context, e proto.Envelope) error {
	e.V = s.protocol
	frame, err := proto.Encode(e)
	if err != nil {
		return err
	}
	if err := s.socket.Write(ctx, websocket.MessageText, frame); err != nil {
		return err
	}
	if s.sent != nil {
		s.sent(e)
	}
	return nil
}

func (c *Client) Protocol() int { return int(c.protocol.Load()) }

// ServerID is the server identity in the most recent authenticated welcome.
func (c *Client) ServerID() string {
	if id := c.serverID.Load(); id != nil {
		return *id
	}
	return ""
}

func (c *Client) New(typ string, re *string, data any) (proto.Envelope, error) {
	now := c.Clock.Now()
	id, err := newID(now)
	if err != nil {
		return proto.Envelope{}, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return proto.Envelope{}, err
	}
	if !proto.IsObject(raw) {
		return proto.Envelope{}, proto.ErrBadMessage
	}
	return proto.Envelope{V: proto.Current, Type: typ, ID: id, Re: re, TS: now.Unix(), Data: raw}, nil
}

func newID(now time.Time) (string, error) {
	// ULID consists of 48 timestamp bits followed by 80 random bits.
	var bits [16]byte
	ts := now.UnixMilli()
	for i := 5; i >= 0; i-- {
		bits[i] = byte(ts)
		ts >>= 8
	}
	if _, err := rand.Read(bits[6:]); err != nil {
		return "", err
	}
	number := new(big.Int).SetBytes(bits[:])
	alphabet := "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var id [26]byte
	for i := 25; i >= 0; i-- {
		id[i] = alphabet[number.Uint64()&31]
		number.Rsh(number, 5)
	}
	return string(id[:]), nil
}

func (c *Client) Send(ctx context.Context, e proto.Envelope) error {
	session := c.currentSession()
	if session == nil {
		return nil
	}
	ctx, cancel := clock.WithTimeout(ctx, c.Clock, 5*time.Second)
	defer cancel()
	return session.Send(ctx, e)
}

// stateReport returns the name of a report that holds the whole state of its module. A refused one that goes out again
// after a newer one would bring the old state back, so only the newest stays queued (S1-AGT-14).
func stateReport(e proto.Envelope) string {
	var report struct {
		Name string `json:"name"`
	}
	if e.Type != "report" || json.Unmarshal(e.Data, &report) != nil || report.Name != "backup.agent_status" {
		return ""
	}
	return report.Name
}

// Durable records the frame before trying the current session. A write failure
// leaves the frame queued for the next welcome.
func (c *Client) Durable(ctx context.Context, e proto.Envelope) error {
	if len(e.Data) > 0 {
		clean, err := redact.JSON(e.Data)
		if err != nil {
			return err
		}
		e.Data = clean
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.Spool.Put(e); err != nil {
		return err
	}
	if name := stateReport(e); name != "" {
		c.Spool.DropOlder(e.ID, func(queued proto.Envelope) bool { return stateReport(queued) == name })
	}
	if session := c.currentSession(); session != nil {
		ctx, cancel := clock.WithTimeout(ctx, c.Clock, 5*time.Second)
		defer cancel()
		if err := session.Send(ctx, e); err != nil {
			slog.Debug("durable frame queued for reconnect", "error", err)
		}
	}
	return nil
}

func (c *Client) Run(ctx context.Context) {
	var retry backoff
	failures := failureLog{clock: c.Clock}
	for ctx.Err() == nil {
		duration, status, err := c.attempt(ctx, failures.connected)
		if ctx.Err() != nil {
			return
		}
		code := int(websocket.CloseStatus(err))
		if reason := retryReason(status, code); reason != "" {
			slog.Warn(reason)
			failures.silent = false
		} else {
			failures.failed(duration, code, err)
		}
		if c.Clock.Sleep(ctx, retry.next(duration, status, code, jitter)) != nil {
			return
		}
	}
}

// Connect runs one session, including its handshake, until it disconnects.
func (c *Client) Connect(ctx context.Context) error {
	_, _, err := c.attempt(ctx, func() {})
	return err
}

func (c *Client) attempt(ctx context.Context, connected func()) (time.Duration, int, error) {
	handshake, cancel := clock.WithTimeout(ctx, c.Clock, 10*time.Second)
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ws, resp, err := websocket.Dial(handshake, c.Socket, &websocket.DialOptions{
		HTTPClient: &noRedirect, HTTPHeader: http.Header{"Authorization": []string{"Bearer " + c.Token}},
	})
	cancel()
	if err != nil {
		if resp != nil {
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			return 0, resp.StatusCode, err
		}
		return 0, 0, err
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(proto.MaxFrame)
	session := &Session{socket: ws, protocol: proto.Current, sent: c.Sent, offline: make(chan struct{})}
	if err := c.welcome(ctx, session); err != nil {
		return 0, 0, err
	}
	start := c.Clock.Now()
	if err := c.activate(ctx, session); err != nil {
		return 0, 0, err
	}
	defer c.disconnect(session)
	connected()
	if c.Ready != nil {
		c.Ready()
	}
	err = c.readLoop(ctx, session)
	return c.Clock.Now().Sub(start), 0, err
}

func (c *Client) activate(ctx context.Context, s *Session) error {
	ctx, cancel := clock.WithTimeout(ctx, c.Clock, 10*time.Second)
	defer cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Spool != nil {
		for _, frame := range c.Spool.Pending() {
			if err := s.Send(ctx, frame); err != nil {
				return err
			}
		}
	}
	return c.markOnline(s)
}

func (c *Client) welcome(ctx context.Context, s *Session) error {
	ctx, cancel := clock.WithTimeout(ctx, c.Clock, 10*time.Second)
	defer cancel()
	hello := c.Hello
	hello.Capabilities = c.Modules.Names()
	message, err := c.New("hello", nil, hello)
	if err != nil {
		return err
	}
	if err = s.Send(ctx, message); err != nil {
		return err
	}
	e, err := read(ctx, s)
	if err != nil {
		return err
	}
	if e.Type == "error" {
		// The gateway sends an error frame immediately before the protocol close.
		_, err = read(ctx, s)
		if err != nil {
			return err
		}
	}
	var welcome proto.Welcome
	if e.Type != "welcome" || e.Re == nil || *e.Re != message.ID || json.Unmarshal(e.Data, &welcome) != nil ||
		welcome.Protocol < hello.Protocol.Min || welcome.Protocol > hello.Protocol.Max || e.V != welcome.Protocol || !proto.IsObject(welcome.Config) {
		return errors.New("invalid welcome")
	}
	s.protocol = welcome.Protocol
	s.seq = c.welcomes.Add(1)
	c.protocol.Store(int64(welcome.Protocol))
	c.serverID.Store(&welcome.ServerID)
	c.Modules.Apply(welcome.Config)
	return nil
}

func read(ctx context.Context, s *Session) (proto.Envelope, error) {
	kind, raw, err := s.socket.Read(ctx)
	if err != nil {
		return proto.Envelope{}, err
	}
	if kind != websocket.MessageText {
		return proto.Envelope{}, proto.ErrBadMessage
	}
	return proto.Decode(raw)
}

func (c *Client) readLoop(ctx context.Context, s *Session) error {
	for {
		e, err := read(ctx, s)
		if errors.Is(err, proto.ErrBadMessage) {
			c.badMessage(ctx, s, nil)
			continue
		}
		if err != nil {
			return err
		}
		if direction, known := proto.DirectionOf(e.Type); e.V != s.protocol || known && direction == proto.AgentToHub {
			c.badMessage(ctx, s, &e.ID)
			continue
		}
		if e.Type == "config" {
			c.Modules.Apply(e.Data)
			if ack, err := c.New("ack", &e.ID, proto.Ack{}); err == nil {
				if err := c.Send(ctx, ack); err != nil {
					return err
				}
			}
		}
		s.handleReply(e)
		c.refused(ctx, s, e)
		if c.Receive != nil {
			c.Receive(ctx, e)
		}
	}
}

func (c *Client) badMessage(ctx context.Context, s *Session, re *string) {
	e, err := c.New("error", re, proto.Error{Code: proto.CodeBadMessage, Message: "invalid hub message"})
	if err == nil {
		ctx, cancel := clock.WithTimeout(ctx, c.Clock, 5*time.Second)
		defer cancel()
		_ = s.Send(ctx, e)
	}
}

// Hello returns the platform fields that are available on every release architecture.
func Hello(version, hostname, os, arch string, cores int) proto.Hello {
	return proto.Hello{
		AgentVersion: version, Protocol: proto.ProtocolRange{Min: 1, Max: proto.Current},
		Host: proto.Host{Hostname: strings.ToValidUTF8(hostname[:min(len(hostname), 128)], ""), OS: os, Platform: os, Arch: arch, Cores: min(cores, 4096), TZ: "UTC"},
	}
}
