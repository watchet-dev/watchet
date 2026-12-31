package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

type session struct {
	g             *Gateway
	peer          Peer
	id            string
	conn          *websocket.Conn
	raw           net.Conn
	ctx           context.Context
	cancel        context.CancelFunc
	done          chan struct{}
	once          sync.Once
	version       int
	stored        bool
	attached      uint64       // attach order, set under g.attachMu: a higher one wrote the server row later
	revoked       RevokeReason // guarded by g.mu
	ready         atomic.Bool
	outstanding   atomic.Int32
	welcomeMu     sync.Mutex
	pushMu        sync.Mutex    // held while a config is built and sent, taken before welcomeMu
	undelivered   chan struct{} // a delivery failed on the hub's side, see deliverPending
	seenMu        sync.Mutex
	lastSeen      time.Time
	pong          <-chan struct{}
	configMu      sync.Mutex
	pending       map[string]chan struct{}
	configWorkers sync.WaitGroup
	greeted       func() // frees the place the connection held before its hello was accepted
}

type captureSocket struct {
	http.ResponseWriter
	raw net.Conn
}

func (w *captureSocket) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	w.raw = conn
	return conn, rw, err
}

func (g *Gateway) serve(w http.ResponseWriter, r *http.Request) error {
	agent, ok := access.AgentFrom(r.Context())
	if !ok {
		return unauthenticated
	}
	if !g.greet(agent.ServerID) {
		return helloBusy
	}
	greeted := sync.OnceFunc(func() { g.greeted(agent.ServerID) })
	defer greeted()
	helloDeadline := g.clock.NewTimer(helloTimeout)
	defer helloDeadline.Stop()
	rw := &captureSocket{ResponseWriter: w}
	pong := make(chan struct{}, 1)
	c, err := websocket.Accept(rw, r, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled,
		OnPongReceived: func(context.Context, []byte) {
			select {
			case pong <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		return nil // Accept wrote the HTTP response.
	}
	c.SetReadLimit(helloLimit)
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	s := &session{
		g: g, peer: Peer(agent), id: db.NewID(g.clock), conn: c, raw: rw.raw,
		ctx: ctx, cancel: cancel, done: make(chan struct{}), version: 1,
		pong: pong, pending: make(map[string]chan struct{}), greeted: greeted,
		undelivered: make(chan struct{}, 1),
	}
	g.mu.Lock()
	if g.stopping {
		g.mu.Unlock()
		s.close(websocket.StatusGoingAway, "going away")
		return nil
	}
	g.sockets[s] = struct{}{}
	g.mu.Unlock()
	defer s.finish()
	s.run(ctx, helloDeadline)
	return nil
}

// greet takes a place for a connection that has not sent its hello, or reports that the server holds them all.
func (g *Gateway) greet(serverID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.greeting[serverID] >= maxGreeting {
		return false
	}
	g.greeting[serverID]++
	return true
}

func (g *Gateway) greeted(serverID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.greeting[serverID]--; g.greeting[serverID] == 0 {
		delete(g.greeting, serverID)
	}
}

func (s *session) run(ctx context.Context, helloDeadline clock.Timer) {
	if code, reason, err := s.check(ctx, s.g.db.Reader()); err != nil {
		s.close(code, reason)
		return
	}
	m, hello, ok := s.readHello(ctx, helloDeadline)
	if !ok {
		return
	}
	chosen, ok := proto.Negotiate(hello.Protocol.Min, hello.Protocol.Max)
	if !ok {
		_ = s.sendError(ctx, &m.ID, proto.CodeUnsupportedVersion)
		s.close(proto.CloseUnsupported, "unsupported version")
		return
	}
	s.version = chosen
	previous, err := s.attach(ctx, hello)
	if err != nil {
		if !errors.Is(err, ErrRevoked) {
			s.close(websocket.StatusInternalError, "internal")
		}
		return
	}
	if previous != nil {
		previous.close(proto.CloseReplaced, "replaced")
	}
	s.greeted()
	s.conn.SetReadLimit(proto.MaxFrame)
	ticker := s.g.clock.NewTicker(20 * time.Second)
	defer ticker.Stop()
	// The config snapshot is taken under welcomeMu (S1-GW-11): a PushConfig that found the session not yet ready
	// ran before it, so the welcome carries that edit, and one that waits for the lock pushes after the welcome.
	s.welcomeMu.Lock()
	data, sections, err := s.welcome(ctx)
	if err != nil {
		s.welcomeMu.Unlock()
		s.close(websocket.StatusInternalError, "configuration unavailable")
		return
	}
	s.ready.Store(true)
	err = s.send(ctx, s.g.frame(s.version, "welcome", &m.ID, data))
	if err != nil {
		s.ready.Store(false)
	}
	s.welcomeMu.Unlock()
	if err != nil {
		s.configError(ctx, err, sections)
		return
	}
	pingDone := make(chan struct{})
	go func() { defer close(pingDone); s.heartbeat(ctx, ticker) }()
	defer func() { s.cancel(); <-pingDone }()
	for _, h := range s.g.onConnect {
		h(ctx, s.peer, hello)
	}
	deliveryDone := make(chan struct{})
	go func() { defer close(deliveryDone); s.deliverPending(ctx) }()
	defer func() { s.cancel(); <-deliveryDone }()
	s.receive(ctx)
}

// welcome builds the welcome message with the current config.
func (s *session) welcome(ctx context.Context) (json.RawMessage, map[string]int, error) {
	config, sections, err := s.g.config(ctx, s.peer.ServerID)
	if err != nil {
		return nil, sections, err
	}
	data, err := json.Marshal(proto.Welcome{ServerID: s.peer.ServerID, Protocol: s.version, ServerTime: s.g.clock.Now().Unix(), Config: config})
	return data, sections, err
}

func (s *session) readHello(ctx context.Context, timer clock.Timer) (proto.Envelope, proto.Hello, bool) {
	defer timer.Stop()
	finished := make(chan struct{})
	watchdog := make(chan struct{})
	go func() {
		defer close(watchdog)
		select {
		case <-timer.C():
			s.close(proto.CloseHello, "hello timeout")
		case <-finished:
		case <-s.ctx.Done():
		}
	}()
	kind, frame, err := s.conn.Read(ctx)
	close(finished)
	<-watchdog
	var hello proto.Hello
	if err != nil {
		return proto.Envelope{}, hello, false
	}
	m, err := proto.Decode(frame)
	if kind != websocket.MessageText || err != nil || m.Type != "hello" || m.V != 1 || m.Re != nil ||
		json.Unmarshal(m.Data, &hello) != nil || hello.Validate() != nil {
		s.close(proto.CloseHello, "invalid hello")
		return proto.Envelope{}, hello, false
	}
	return m, hello, true
}

func (s *session) attach(ctx context.Context, hello proto.Hello) (*session, error) {
	s.g.attachMu.Lock()
	defer s.g.attachMu.Unlock()
	s.g.attaches++
	s.attached = s.g.attaches
	// Only one handshake publishes state at a time. A rotation is also checked
	// before publication, in case it committed after the hello write.
	err := s.Write(ctx, func(tx *db.Tx) error { return setConnected(ctx, tx, s.peer, s.id, hello) })
	if err != nil {
		return nil, err
	}
	s.stored = true
	code, reason, err := s.check(ctx, s.g.db.Reader())
	s.g.mu.Lock()
	switch {
	case s.revoked != 0:
		code, reason = revocationClose(s.revoked)
		err = ErrRevoked
	case s.g.stopping:
		code, reason, err = websocket.StatusGoingAway, "going away", ErrRevoked
	}
	previous := s.g.live[s.peer.ServerID]
	if err == nil {
		s.g.live[s.peer.ServerID] = s
	}
	s.g.mu.Unlock()
	if err != nil {
		s.close(code, reason)
		return nil, err
	}
	s.lastSeen = s.g.clock.Now()
	return previous, nil
}

func (s *session) Peer() Peer { return s.peer }

func (s *session) check(ctx context.Context, q db.Querier) (websocket.StatusCode, string, error) {
	if err := ctx.Err(); err != nil {
		return websocket.StatusGoingAway, "going away", err
	}
	gen, status, err := peerStatus(ctx, q, s.peer)
	switch {
	case errors.Is(err, db.ErrNotFound):
		return proto.CloseDeleted, "server deleted", ErrRevoked
	case err != nil:
		return websocket.StatusInternalError, "internal", err
	case gen != s.peer.TokenGen:
		return proto.CloseRevoked, "token revoked", ErrRevoked
	case status != workspaces.Active:
		return proto.CloseRevoked, "workspace inactive", ErrRevoked
	default:
		return 0, "", nil
	}
}

func (s *session) Write(ctx context.Context, fn func(*db.Tx) error) error {
	return s.write(ctx, false, fn)
}

// Verify checks the peer in the caller's transaction and closes revoked sessions after commit.
func (s *session) Verify(ctx context.Context, tx *db.Tx) error {
	code, reason, err := s.check(ctx, tx)
	if errors.Is(err, ErrRevoked) {
		tx.AfterCommit(func() { s.close(code, reason) })
	}
	return err
}

func (s *session) write(ctx context.Context, low bool, fn func(*db.Tx) error) error {
	write := s.g.db.Write
	if low {
		write = s.g.db.WriteLow
	}
	var code websocket.StatusCode
	var reason string
	err := write(ctx, func(tx *db.Tx) error {
		var err error
		code, reason, err = s.check(ctx, tx)
		if err != nil {
			return err
		}
		return fn(tx)
	})
	if errors.Is(err, ErrRevoked) && code != 0 {
		s.close(code, reason)
	}
	return err
}

func (s *session) finish() {
	s.cancel()
	_ = s.conn.CloseNow()
	s.ready.Store(false)
	s.configMu.Lock()
	clear(s.pending)
	s.configMu.Unlock()
	s.configWorkers.Wait()
	if s.stored {
		s.g.queueCleanup(s.peer, s.id, s.attached)
	}
	s.g.mu.Lock()
	delete(s.g.sockets, s)
	if s.g.live[s.peer.ServerID] == s {
		delete(s.g.live, s.peer.ServerID)
	}
	s.g.mu.Unlock()
	close(s.done)
}

func (s *session) close(code websocket.StatusCode, reason string) {
	s.once.Do(func() {
		s.ready.Store(false)
		if s.raw != nil {
			_ = s.raw.SetDeadline(socketDeadline())
		}
		_ = s.conn.Close(code, reason)
		s.cancel()
		s.g.noteClose(s, code)
	})
}

func (s *session) send(ctx context.Context, m proto.Envelope) error {
	frame, err := proto.Encode(m)
	if err != nil {
		return err
	}
	bounded, cancel := clock.WithTimeout(ctx, clock.Real(), 5*time.Second)
	defer cancel()
	return s.conn.Write(bounded, websocket.MessageText, frame)
}

func (s *session) sendError(ctx context.Context, re *string, code string) error {
	data, err := json.Marshal(proto.Error{Code: code, Message: stringsForCode(code)})
	if err != nil {
		return err
	}
	return s.send(ctx, s.g.frame(s.version, "error", re, data))
}

func (s *session) sendLive(ctx context.Context, m proto.Envelope) error {
	if !s.welcomed() {
		return ErrAgentOffline
	}
	return s.send(ctx, m)
}

// welcomed waits for a welcome under way and reports whether the session takes messages.
func (s *session) welcomed() bool {
	s.welcomeMu.Lock()
	defer s.welcomeMu.Unlock()
	return s.ready.Load()
}

func stringsForCode(code string) string {
	switch code {
	case proto.CodeUnsupportedVersion:
		return "Unsupported protocol version"
	case proto.CodeBadMessage:
		return "Invalid message"
	case proto.CodeBusy:
		return "Busy"
	default:
		return "Internal error"
	}
}

func (s *session) receive(ctx context.Context) {
	tokens, previous := float64(100), s.g.clock.Now()
	for {
		kind, frame, err := s.conn.Read(ctx)
		if err != nil {
			// The agent answers the close frame only when it is alive and well: two of them share the token.
			if websocket.CloseStatus(err) == proto.CloseReplaced {
				s.g.noteReplaced(ctx, s.peer.ServerID)
			}
			return
		}
		now := s.g.clock.Now()
		tokens = min(100, tokens+now.Sub(previous).Seconds()*50)
		previous = now
		if tokens < 1 {
			s.close(websocket.StatusPolicyViolation, "rate limit")
			return
		}
		tokens--
		s.touch(ctx, now)
		m, err := proto.Decode(frame)
		if kind != websocket.MessageText || err != nil {
			_ = s.sendError(ctx, nil, proto.CodeBadMessage)
			continue
		}
		if err := s.dispatch(ctx, m); err != nil {
			if errors.Is(err, ErrRevoked) || s.ctx.Err() != nil {
				return
			}
			code := proto.CodeInternal
			if errors.Is(err, ErrBadMessage) {
				code = proto.CodeBadMessage
			} else {
				s.g.log.WarnContext(ctx, "agent message failed", "server_id", s.peer.ServerID, "type", m.Type, "error", err)
			}
			_ = s.sendError(ctx, &m.ID, code)
		}
	}
}

func (s *session) heartbeat(ctx context.Context, ticker clock.Ticker) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.pong:
			s.touch(ctx, s.g.clock.Now())
		case <-ticker.C():
			if !s.ping(ctx) {
				return
			}
			s.touch(ctx, s.g.clock.Now())
		}
	}
}

func (s *session) ping(ctx context.Context) bool {
	timer := s.g.clock.NewTimer(10 * time.Second)
	defer timer.Stop()
	done := make(chan struct{})
	var pingErr error
	go func() {
		pingErr = s.conn.Ping(ctx)
		close(done)
	}()
	select {
	case <-done:
		if pingErr != nil && ctx.Err() == nil {
			s.close(websocket.StatusInternalError, "ping failed")
		}
		return pingErr == nil
	case <-timer.C():
		// Send the close frame before canceling Ping. Cancellation can close
		// the transport while its control frame is still being flushed.
		s.close(websocket.StatusInternalError, "ping timeout")
		<-done
	case <-ctx.Done():
		<-done
	}
	return false
}

func (s *session) touch(ctx context.Context, now time.Time) {
	s.seenMu.Lock()
	if now.Sub(s.lastSeen) < 10*time.Second {
		s.seenMu.Unlock()
		return
	}
	s.lastSeen = now
	s.seenMu.Unlock()
	err := s.write(ctx, true, func(tx *db.Tx) error { return touchSession(ctx, tx, s.peer, s.id, now.UnixMilli()) })
	if err != nil && !errors.Is(err, ErrRevoked) && s.ctx.Err() == nil {
		s.g.log.WarnContext(ctx, "could not update agent activity", "server_id", s.peer.ServerID, "error", err)
	}
}

func setConnected(ctx context.Context, tx *db.Tx, p Peer, id string, h proto.Hello) error {
	// Host facts are persisted and displayed. Scrub tokens embedded in text.
	raw, err := json.Marshal(h.Host)
	if err != nil {
		return err
	}
	caps := h.Capabilities
	if caps == nil {
		caps = []string{}
	}
	capabilities, err := json.Marshal(caps)
	if err != nil {
		return err
	}
	return recordHello(ctx, tx, p, id, redact.String(h.AgentVersion), redact.String(string(raw)), string(capabilities))
}
