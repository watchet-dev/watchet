package conn

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

func (c *Client) currentSession() *Session {
	c.onlineMu.Lock()
	defer c.onlineMu.Unlock()
	return c.online
}

func (c *Client) markOnline(s *Session) error {
	c.onlineMu.Lock()
	previous := c.online
	if previous != nil && previous.seq > s.seq {
		c.onlineMu.Unlock()
		return module.ErrOffline
	}
	if previous != nil {
		previous.retire()
	}
	c.online = s
	if c.changed != nil {
		close(c.changed)
		c.changed = nil
	}
	c.onlineMu.Unlock()
	if previous != nil {
		_ = previous.socket.CloseNow()
	}
	return nil
}

func (c *Client) disconnect(s *Session) {
	c.onlineMu.Lock()
	if c.online == s {
		c.online = nil
	}
	c.onlineMu.Unlock()
	s.retire()
}

func (s *Session) retire() {
	s.replyMu.Lock()
	defer s.replyMu.Unlock()
	s.retired.Do(func() { close(s.offline) })
}

// WaitOnline returns the sequence of a session after welcome and spool flush.
func (c *Client) WaitOnline(ctx context.Context) (uint64, error) {
	for {
		c.onlineMu.Lock()
		if c.online != nil {
			seq := c.online.seq
			c.onlineMu.Unlock()
			return seq, nil
		}
		if c.changed == nil {
			c.changed = make(chan struct{})
		}
		changed := c.changed
		c.onlineMu.Unlock()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-changed:
		}
	}
}

// Request sends a message on the ready session and waits for its correlated answer.
func (c *Client) Request(ctx context.Context, typ string, data any) error {
	session := c.currentSession()
	if seq := module.SessionFromContext(ctx); session == nil || seq != 0 && session.seq != seq {
		return module.ErrOffline
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	envelope, err := c.New(typ, nil, data)
	if err != nil {
		return err
	}
	answer := session.expectReply(envelope.ID)
	defer session.forgetReply(envelope.ID)
	select {
	case <-session.offline:
		return module.ErrOffline
	default:
	}
	writeCtx, cancel := clock.WithTimeout(ctx, c.Clock, 5*time.Second)
	err = session.Send(writeCtx, envelope)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, proto.ErrTooLarge) || errors.Is(err, proto.ErrBadMessage) {
			return err
		}
		return module.ErrOffline
	}
	select {
	case err := <-answer:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-session.offline:
		select {
		case err := <-answer:
			return err
		default:
			if err := ctx.Err(); err != nil {
				return err
			}
			return module.ErrOffline
		}
	}
}

func (s *Session) expectReply(id string) <-chan error {
	answer := make(chan error, 1)
	s.replyMu.Lock()
	if s.replies == nil {
		s.replies = make(map[string]chan error)
	}
	s.replies[id] = answer
	s.replyMu.Unlock()
	return answer
}

func (s *Session) forgetReply(id string) {
	s.replyMu.Lock()
	delete(s.replies, id)
	s.replyMu.Unlock()
}

func (s *Session) handleReply(e proto.Envelope) {
	if e.Re == nil {
		return
	}
	var err error
	switch e.Type {
	case "ack":
	case "error":
		var body proto.Error
		if json.Unmarshal(e.Data, &body) != nil || body.Code == "" {
			return
		}
		err = &module.HubError{Code: body.Code}
	default:
		return
	}
	s.replyMu.Lock()
	defer s.replyMu.Unlock()
	select {
	case <-s.offline:
		return
	default:
	}
	if answer, ok := s.replies[*e.Re]; ok {
		delete(s.replies, *e.Re)
		answer <- err
	}
}
