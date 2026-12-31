package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/proto"
)

var (
	errRegistryEntry = errors.New("invalid agent registry entry")
	messageName      = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
)

//nolint:contextcheck // Tx.Context inherits the request and rejects nested writer calls from hooks.
func transactionContext(_ context.Context, tx *db.Tx) context.Context { return tx.Context() }

func (g *Gateway) OnMessage(kind string, h func(context.Context, Session, proto.Envelope) error) error {
	if h == nil || !g.canRegisterMessage(kind) {
		return errRegistryEntry
	}
	g.messages[kind] = h
	return nil
}

type asyncHandler = func(context.Context, Session, proto.Envelope, func(error)) error

func (g *Gateway) OnMessageAsync(kind string, h asyncHandler) error {
	if h == nil || !g.canRegisterMessage(kind) {
		return errRegistryEntry
	}
	g.async[kind] = h
	return nil
}

func (g *Gateway) canRegisterMessage(kind string) bool {
	_, builtin := proto.DirectionOf(kind)
	return !g.frozen && !builtin && messageName.MatchString(kind) && g.messages[kind] == nil && g.async[kind] == nil
}

func (g *Gateway) OnReport(name string, h func(context.Context, *db.Tx, Peer, string, json.RawMessage) error) error {
	if g.frozen || name == "" || h == nil || g.reports[name] != nil {
		return errRegistryEntry
	}
	g.reports[name] = h
	return nil
}

func (g *Gateway) OnConnect(h func(context.Context, Peer, proto.Hello)) error {
	if g.frozen || h == nil {
		return errRegistryEntry
	}
	g.onConnect = append(g.onConnect, h)
	return nil
}

type configSection struct {
	name  string
	build func(context.Context, string) (any, error)
}

func (g *Gateway) RegisterConfig(key string, f func(context.Context, string) (any, error)) error {
	if g.frozen || key == "" || f == nil || slices.ContainsFunc(g.configs, func(c configSection) bool { return c.name == key }) {
		return errRegistryEntry
	}
	g.configs = append(g.configs, configSection{key, f})
	return nil
}

func (g *Gateway) config(ctx context.Context, serverID string) (json.RawMessage, map[string]int, error) {
	var buf bytes.Buffer
	sizes := make(map[string]int, len(g.configs))
	buf.WriteByte('{')
	for i, section := range g.configs {
		value, err := section.build(ctx, serverID)
		if err != nil {
			return nil, nil, err
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, nil, err
		}
		sizes[section.name] = len(raw)
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(section.name)
		if err != nil {
			return nil, nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(raw)
	}
	buf.WriteByte('}')
	return buf.Bytes(), sizes, nil
}

func (s *session) configError(ctx context.Context, err error, sizes map[string]int) {
	if errors.Is(err, proto.ErrTooLarge) {
		s.g.log.ErrorContext(ctx, "agent config exceeds message limit", "server_id", s.peer.ServerID, "sections", sizes)
		s.close(websocket.StatusInternalError, "configuration too large")
	}
}

// PushConfig sends the current config to the server's live session. Two edits close together push at once: the snapshot
// is taken and sent under one lock, so the last config an agent gets is the newest (S1-GW-11).
func (g *Gateway) PushConfig(ctx context.Context, serverID string) error {
	g.mu.Lock()
	s := g.live[serverID]
	g.mu.Unlock()
	if s == nil {
		return nil
	}
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	// An attached session still building its welcome counts too: this waits for the welcome, or finds the session not
	// ready, whose welcome is built after this edit.
	if !s.welcomed() {
		return nil
	}
	data, sizes, err := g.config(ctx, serverID)
	if err != nil {
		return err
	}
	m := g.frame(s.version, "config", nil, data)
	s.watchConfig(m.ID)
	if err := s.sendLive(ctx, m); err != nil {
		s.ackConfig(m.ID)
		if errors.Is(err, ErrAgentOffline) {
			return nil
		}
		s.configError(ctx, err, sizes)
		return err
	}
	return nil
}

func (s *session) watchConfig(id string) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	acked := make(chan struct{})
	s.pending[id] = acked
	timer := s.g.clock.NewTimer(30 * time.Second)
	s.configWorkers.Go(func() {
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
		case <-acked:
		case <-timer.C():
			if s.ackConfig(id) {
				s.g.log.WarnContext(s.ctx, "agent config ack timed out", "server_id", s.peer.ServerID, "message_id", id)
			}
		}
	})
}

func (s *session) ackConfig(id string) bool {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	acked, ok := s.pending[id]
	if ok {
		delete(s.pending, id)
		close(acked)
	}
	return ok
}

// messageSession records the transaction that makes an incoming message durable.
type messageSession struct {
	*session
	attempted bool
	committed bool
}

func (m *messageSession) Write(ctx context.Context, fn func(*db.Tx) error) error {
	if m.attempted {
		return errors.New("agent message has already attempted its write")
	}
	m.attempted = true
	err := m.session.Write(ctx, fn)
	m.committed = err == nil
	return err
}

func (s *session) dispatch(ctx context.Context, m proto.Envelope) error {
	dir, builtin := proto.DirectionOf(m.Type)
	if m.V != s.version || dir == proto.HubToAgent || m.Type == "hello" {
		return ErrBadMessage
	}
	switch m.Type {
	case "ack":
		if m.Re == nil || !emptyData(m.Data) {
			return ErrBadMessage
		}
		s.ackConfig(*m.Re)
		return nil
	case "error":
		var body proto.Error
		if json.Unmarshal(m.Data, &body) != nil || body.Code == "" {
			return ErrBadMessage
		}
		return nil
	case "report":
		var body proto.Report
		if m.Re != nil || json.Unmarshal(m.Data, &body) != nil || !proto.IsObject(body.Data) {
			return ErrBadMessage
		}
		handler := s.g.reports[body.Name]
		if handler == nil {
			return ErrBadMessage
		}
		return s.handleDurable(ctx, m, func(ctx context.Context, session Session, _ proto.Envelope) error {
			return session.Write(ctx, func(tx *db.Tx) error {
				return handler(transactionContext(ctx, tx), tx, session.Peer(), m.ID, body.Data)
			})
		})
	case "command_ack":
		if m.Re == nil || !emptyData(m.Data) {
			return ErrBadMessage
		}
		return s.commandAck(ctx, *m.Re)
	case "command_progress":
		if m.Re == nil {
			return ErrBadMessage
		}
		return s.commandProgress(ctx, m)
	case "command_result":
		if m.Re == nil {
			return ErrBadMessage
		}
		return s.commandResult(ctx, m)
	default:
		if h := s.g.async[m.Type]; h != nil {
			return s.handleAsync(ctx, m, h)
		}
		if h := s.g.messages[m.Type]; h != nil {
			return s.handleDurable(ctx, m, h)
		}
		if !builtin {
			s.g.log.DebugContext(ctx, "unknown agent message type", "server_id", s.peer.ServerID, "type", m.Type)
			return nil
		}
		return ErrBadMessage
	}
}

func (s *session) handleAsync(ctx context.Context, m proto.Envelope, handler asyncHandler) error {
	if s.outstanding.Add(1) > 8 {
		s.outstanding.Add(-1)
		return s.sendError(ctx, &m.ID, proto.CodeBusy)
	}
	answer := func(err error) {
		s.outstanding.Add(-1)
		go s.answerAsync(m, err)
	}
	var called atomic.Bool
	var mu sync.Mutex
	var returned, accepted, early bool
	var outcome error
	err := handler(ctx, s, m, func(err error) {
		if called.Swap(true) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if !returned {
			early, outcome = true, err
		} else if accepted {
			answer(err)
		}
	})
	mu.Lock()
	returned, accepted = true, err == nil
	if accepted && early {
		answer(outcome)
	}
	mu.Unlock()
	if err != nil {
		s.outstanding.Add(-1)
		if !errors.Is(err, ErrBadMessage) {
			s.g.log.WarnContext(ctx, "async agent message rejected", "server_id", s.peer.ServerID, "type", m.Type, "error", err)
			return s.sendError(ctx, &m.ID, proto.CodeInternal)
		}
	}
	return err
}

func (s *session) answerAsync(m proto.Envelope, err error) {
	ctx := s.ctx
	if ctx.Err() != nil || errors.Is(err, ErrRevoked) {
		return
	}
	switch {
	case err == nil:
		_ = s.sendAck(ctx, m.ID)
	case errors.Is(err, db.ErrBusy), errors.Is(err, db.ErrDiskLow):
		_ = s.sendError(ctx, &m.ID, proto.CodeBusy)
	default:
		s.g.log.WarnContext(ctx, "async agent message failed", "server_id", s.peer.ServerID, "type", m.Type, "error", err)
		_ = s.sendError(ctx, &m.ID, proto.CodeInternal)
	}
}

func emptyData(raw json.RawMessage) bool {
	var data map[string]json.RawMessage
	return json.Unmarshal(raw, &data) == nil && len(data) == 0
}

func (s *session) handleDurable(ctx context.Context, m proto.Envelope, h func(context.Context, Session, proto.Envelope) error) error {
	write := &messageSession{session: s}
	if err := h(ctx, write, m); err != nil {
		return err
	}
	if !write.committed {
		return errors.New("agent message was not committed")
	}
	return s.sendAck(ctx, m.ID)
}

func (s *session) sendAck(ctx context.Context, id string) error {
	return s.send(ctx, s.g.frame(s.version, "ack", &id, json.RawMessage(`{}`)))
}
