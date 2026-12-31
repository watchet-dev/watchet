package conn

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

const (
	firstResend = 10 * time.Second
	maxResend   = 5 * time.Minute
)

type resend struct {
	delay   time.Duration
	waiting bool
}

// refused handles the hub's error about a spooled frame (S1-GW-9). A hub that could not store it gets the same frame
// again while the session lasts; sessions live for weeks, so waiting for the next one would lose a backup's result for
// as long. A frame the hub calls invalid leaves the spool: it would be refused at every connect.
func (c *Client) refused(ctx context.Context, s *Session, e proto.Envelope) {
	if e.Re == nil || c.Spool == nil {
		return
	}
	id := *e.Re
	if e.Type == "ack" {
		s.replyMu.Lock()
		delete(s.resends, id)
		s.replyMu.Unlock()
	}
	if e.Type != "error" {
		return
	}
	var body proto.Error
	if json.Unmarshal(e.Data, &body) != nil {
		return
	}
	switch body.Code {
	case proto.CodeBadMessage:
		if c.Spool.Drop(id) {
			slog.Warn("the hub refused a message, dropped it", "id", id)
		}
	case proto.CodeInternal, proto.CodeBusy:
		if _, queued := c.Spool.Get(id); queued {
			if r := s.nextResend(id); r != nil {
				go c.resendAfter(ctx, s, id, r)
			}
		}
	}
}

// nextResend plans a resend, or returns nil while one waits.
func (s *Session) nextResend(id string) *resend {
	s.replyMu.Lock()
	defer s.replyMu.Unlock()
	if s.resends == nil {
		s.resends = make(map[string]*resend)
	}
	r := s.resends[id]
	if r == nil {
		r = &resend{}
		s.resends[id] = r
	}
	if r.waiting {
		return nil
	}
	r.delay = min(max(firstResend, 2*r.delay), maxResend)
	r.waiting = true
	return r
}

func (c *Client) resendAfter(ctx context.Context, s *Session, id string, r *resend) {
	timer := c.Clock.NewTimer(r.delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-s.offline: // the next welcome sends the whole spool
		return
	case <-timer.C():
	}
	s.replyMu.Lock()
	r.waiting = false
	s.replyMu.Unlock()
	frame, queued := c.Spool.Get(id)
	if !queued {
		return
	}
	ctx, cancel := clock.WithTimeout(ctx, c.Clock, 5*time.Second)
	defer cancel()
	if err := s.Send(ctx, frame); err != nil {
		slog.Debug("spooled frame waits for the next connect", "id", id, "error", err)
	}
}
