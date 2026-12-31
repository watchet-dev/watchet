package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/proto"
)

type Session interface {
	Peer() Peer
	Write(ctx context.Context, fn func(*db.Tx) error) error
	Verify(ctx context.Context, tx *db.Tx) error
}

// A connection before its hello is bounded in time, size and number, so that one token cannot hold the hub's memory
// (S1-GW-14). The largest valid hello is a few KiB.
const (
	helloTimeout = 10 * time.Second
	helloLimit   = 16 << 10
	maxGreeting  = 4
)

type RevokeReason = servers.RevokeReason

const (
	RevokeToken     = servers.RevokeToken
	RevokeWorkspace = servers.RevokeWorkspace
	RevokeDeleted   = servers.RevokeDeleted
)

var (
	ErrRevoked      = errors.New("agent revoked")
	ErrBadMessage   = errors.New("bad agent message")
	unauthenticated = &httpx.Error{Status: 401, Code: "unauthenticated", Message: "Authentication required"}
	helloBusy       = &httpx.Error{
		Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "Too many connections wait for their hello", RetryAfter: helloTimeout,
	}
	inactive = &httpx.Error{Status: 403, Code: "workspace_inactive", Message: "Workspace is not active"}
)

type Gateway struct {
	db     *db.DB
	clock  clock.Clock
	log    *slog.Logger
	frozen bool

	messages    map[string]func(context.Context, Session, proto.Envelope) error
	async       map[string]asyncHandler
	reports     map[string]func(context.Context, *db.Tx, Peer, string, json.RawMessage) error
	configs     []configSection
	onConnect   []func(context.Context, Peer, proto.Hello)
	results     map[string]func(context.Context, *db.Tx, Peer, CommandResult) error
	lateResults map[string]func(context.Context, *db.Tx, Peer, CommandResult) error
	sent        map[string]func(context.Context, *db.Tx, Peer, string) error
	progress    map[string][]func(ProgressEvent)

	mu           sync.Mutex
	stopping     bool
	attachMu     sync.Mutex
	attaches     uint64 // sessions attached so far, guarded by attachMu
	live         map[string]*session
	sockets      map[*session]struct{}
	greeting     map[string]int // by server id: connections whose hello is not accepted yet
	requests     map[string]map[*httpRequest]context.CancelFunc
	waiters      map[string]chan CommandResult
	finalRetries map[string]finalRetry
	replaced     map[string]*replacements // by server id, see shared.go
	cleanupMu    sync.Mutex
	cleanups     map[string]pendingClear // by server id: one entry per server, the session attached last wins
	cleanupKick  chan struct{}
	sweepCancel  context.CancelFunc
	sweepDone    chan struct{}
}
type httpRequest struct{ ctx context.Context }

func New(d *db.DB, c clock.Clock, logger *slog.Logger) *Gateway {
	return &Gateway{
		db: d, clock: c, log: logger,
		messages:    make(map[string]func(context.Context, Session, proto.Envelope) error),
		async:       make(map[string]asyncHandler),
		reports:     make(map[string]func(context.Context, *db.Tx, Peer, string, json.RawMessage) error),
		results:     make(map[string]func(context.Context, *db.Tx, Peer, CommandResult) error),
		lateResults: make(map[string]func(context.Context, *db.Tx, Peer, CommandResult) error),
		sent:        make(map[string]func(context.Context, *db.Tx, Peer, string) error),
		progress:    make(map[string][]func(ProgressEvent)), waiters: make(map[string]chan CommandResult),
		cleanups: make(map[string]pendingClear), cleanupKick: make(chan struct{}, 1),
		live: make(map[string]*session), sockets: make(map[*session]struct{}), greeting: make(map[string]int), requests: make(map[string]map[*httpRequest]context.CancelFunc),
		finalRetries: make(map[string]finalRetry), replaced: make(map[string]*replacements),
	}
}

func (g *Gateway) Freeze() { g.frozen = true }

func (g *Gateway) Register(r *httpx.Router, accessSvc *access.Service, ws *workspaces.Service) error {
	if err := accessSvc.RegisterMachineAuth("agent", g.machineAuth); err != nil {
		return err
	}
	if err := ws.OnStatusChange(g.statusChanged); err != nil {
		return err
	}
	r.Handle("GET /api/watchet/agent/ws", access.Machine("agent"), g.serve, httpx.Hosts(httpx.MachineHost), httpx.Upgrade())
	return nil
}

func (g *Gateway) Start(ctx context.Context) error {
	if err := g.db.Write(ctx, func(tx *db.Tx) error {
		return resetSessions(tx.Context(), tx)
	}); err != nil {
		return err
	}
	if err := g.finishOnStart(ctx); err != nil {
		return err
	}
	sweeper, cancel := context.WithCancel(ctx)
	g.sweepCancel = cancel
	g.sweepDone = make(chan struct{})
	ticker := g.clock.NewTicker(5 * time.Second)
	var workers sync.WaitGroup
	workers.Go(func() { g.runSweeper(sweeper, ticker) })
	workers.Go(func() { g.runCleanup(sweeper) })
	go func() { workers.Wait(); close(g.sweepDone) }()
	return nil
}

func (g *Gateway) Stop(ctx context.Context) error {
	g.mu.Lock()
	g.stopping = true
	sockets := make([]*session, 0, len(g.sockets))
	for s := range g.sockets {
		sockets = append(sockets, s)
	}
	for _, requests := range g.requests {
		for _, cancel := range requests {
			cancel()
		}
	}
	clear(g.requests)
	g.mu.Unlock()
	if g.sweepCancel != nil {
		g.sweepCancel()
	}
	for _, s := range sockets {
		go s.close(websocket.StatusGoingAway, "going away")
	}
	for _, s := range sockets {
		select {
		case <-s.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if g.sweepDone != nil {
		select {
		case <-g.sweepDone:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (g *Gateway) machineAuth(r *http.Request) (access.Principal, func(), error) {
	peer, err := g.authenticate(r)
	if err != nil {
		return access.Principal{}, nil, err
	}
	agent := access.Agent(peer)
	return access.Principal{Machine: "agent", Agent: &agent}, nil, nil
}

func (g *Gateway) authenticate(r *http.Request) (Peer, error) {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return Peer{}, unauthenticated
	}
	scheme, token, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return Peer{}, unauthenticated
	}
	return g.authenticateToken(r.Context(), token)
}

func (g *Gateway) authenticateToken(ctx context.Context, token string) (Peer, error) {
	if len(token) != 47 || !strings.HasPrefix(token, "wta_") {
		return Peer{}, unauthenticated
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(token[4:]); err != nil {
		return Peer{}, unauthenticated
	}
	peer, err := peerByToken(ctx, g.db.Reader(), auth.TokenHash(token))
	if errors.Is(err, db.ErrNotFound) {
		return Peer{}, unauthenticated
	}
	return peer, err
}

// AuthenticateHTTP binds the request context to the lifetime of its agent credential.
func (g *Gateway) AuthenticateHTTP(r *http.Request) (Peer, func(), error) {
	var peer Peer
	var err error
	if user, token, ok := r.BasicAuth(); ok && len(r.Header.Values("Authorization")) == 1 {
		peer, err = g.authenticateToken(r.Context(), token)
		if err == nil && user != peer.ServerID {
			err = unauthenticated
		}
	} else {
		peer, err = g.authenticate(r)
	}
	if err != nil {
		return Peer{}, nil, err
	}
	child, cancel := context.WithCancel(r.Context())
	key := &httpRequest{ctx: child}
	g.mu.Lock()
	if g.stopping {
		g.mu.Unlock()
		cancel()
		return Peer{}, nil, unauthenticated
	}
	requests := g.requests[peer.ServerID]
	if requests == nil {
		requests = make(map[*httpRequest]context.CancelFunc)
		g.requests[peer.ServerID] = requests
	}
	requests[key] = cancel
	g.mu.Unlock()
	cleanup := func() {
		cancel()
		g.mu.Lock()
		defer g.mu.Unlock()
		requests := g.requests[peer.ServerID]
		delete(requests, key)
		if len(requests) == 0 {
			delete(g.requests, peer.ServerID)
		}
	}

	current, status, err := peerStatus(child, g.db.Reader(), peer)
	g.mu.Lock()
	_, registered := g.requests[peer.ServerID][key]
	g.mu.Unlock()
	if !registered || errors.Is(err, db.ErrNotFound) || err == nil && current != peer.TokenGen {
		cleanup()
		return Peer{}, nil, unauthenticated
	}
	if err != nil {
		cleanup()
		return Peer{}, nil, err
	}
	if status != workspaces.Active {
		cleanup()
		return Peer{}, nil, inactive
	}
	*r = *r.WithContext(child)
	return peer, cleanup, nil
}

func (g *Gateway) statusChanged(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, _, next workspaces.Status) error {
	if next == workspaces.Active {
		return nil
	}
	ids, err := servers.IDs(ctx, tx, ws.ID)
	if err != nil {
		return err
	}
	tx.AfterCommit(func() {
		var group sync.WaitGroup
		for _, id := range ids {
			group.Go(func() { g.Revoke(id, RevokeWorkspace) })
		}
		group.Wait()
	})
	return nil
}

func (g *Gateway) Revoke(serverID string, why RevokeReason) {
	g.mu.Lock()
	var sockets []*session
	for s := range g.sockets {
		if s.peer.ServerID == serverID {
			s.revoked = why
			sockets = append(sockets, s)
		}
	}
	delete(g.live, serverID)
	delete(g.replaced, serverID)
	requests := g.requests[serverID]
	delete(g.requests, serverID)
	g.mu.Unlock()
	for _, cancel := range requests {
		cancel()
	}
	code, reason := revocationClose(why)
	var group sync.WaitGroup
	for _, s := range sockets {
		group.Go(func() { s.close(code, reason) })
	}
	group.Wait()
}

func revocationClose(why RevokeReason) (websocket.StatusCode, string) {
	switch why {
	case RevokeWorkspace:
		return proto.CloseRevoked, "workspace inactive"
	case RevokeDeleted:
		return proto.CloseDeleted, "server deleted"
	default:
		return proto.CloseRevoked, "token revoked"
	}
}

func (g *Gateway) liveSession(id string) *session {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.live[id]
	if s != nil && s.ready.Load() {
		return s
	}
	return nil
}

func (g *Gateway) Connected(serverID string) bool { return g.liveSession(serverID) != nil }

func (g *Gateway) frame(v int, kind string, re *string, data json.RawMessage) proto.Envelope {
	return proto.Envelope{V: v, Type: kind, ID: db.NewID(g.clock), Re: re, TS: g.clock.Now().Unix(), Data: data}
}

func (g *Gateway) noteClose(s *session, code websocket.StatusCode) {
	g.log.DebugContext(s.ctx, "agent session closed", "server_id", s.peer.ServerID, "code", int(code))
}

func socketDeadline() time.Time { return clock.Real().Now().Add(500 * time.Millisecond) }

type pendingClear struct {
	peer     Peer
	id       string
	attached uint64
}

// queueCleanup asks the single cleanup worker to clear a closed session's row. The
// entry of the session attached later wins, whichever closes last: the row holds the
// later session, and clearSession is guarded by the session id, so the clear of an
// earlier one would change nothing (S1-GW-6).
func (g *Gateway) queueCleanup(peer Peer, id string, attached uint64) {
	g.cleanupMu.Lock()
	if queued, ok := g.cleanups[peer.ServerID]; !ok || queued.attached < attached {
		g.cleanups[peer.ServerID] = pendingClear{peer: peer, id: id, attached: attached}
	}
	g.cleanupMu.Unlock()
	select {
	case g.cleanupKick <- struct{}{}:
	default:
	}
}

// runCleanup clears closed sessions until the hub stops, retrying failed writes
// (a busy writer, or low disk rejecting low-priority work) with bounded backoff.
func (g *Gateway) runCleanup(ctx context.Context) {
	wall := clock.Real()
	const initialBackoff = 50 * time.Millisecond
	delay := initialBackoff
	for {
		select {
		case <-ctx.Done():
			return
		case <-g.cleanupKick:
		}
		for g.clearPending(ctx) {
			if delay == initialBackoff {
				g.log.WarnContext(ctx, "will retry clearing agent sessions")
			}
			if wall.Sleep(ctx, delay) != nil {
				return
			}
			delay = min(delay*2, 2*time.Second)
		}
		delay = initialBackoff
	}
}

// clearPending tries every queued clear once and reports whether any is left.
func (g *Gateway) clearPending(ctx context.Context) bool {
	g.cleanupMu.Lock()
	batch := make([]pendingClear, 0, len(g.cleanups))
	for _, c := range g.cleanups {
		batch = append(batch, c)
	}
	g.cleanupMu.Unlock()
	for _, c := range batch {
		if ctx.Err() != nil {
			return false
		}
		attempt, cancel := clock.WithTimeout(ctx, clock.Real(), 250*time.Millisecond)
		err := g.db.WriteLow(attempt, func(tx *db.Tx) error { return clearSession(attempt, tx, c.peer, c.id) })
		cancel()
		if err != nil && !errors.Is(err, db.ErrClosed) {
			continue
		}
		g.cleanupMu.Lock()
		if g.cleanups[c.peer.ServerID] == c {
			delete(g.cleanups, c.peer.ServerID)
		}
		g.cleanupMu.Unlock()
	}
	g.cleanupMu.Lock()
	defer g.cleanupMu.Unlock()
	return len(g.cleanups) > 0
}
