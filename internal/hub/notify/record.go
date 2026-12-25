package notify

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// maxRecordDelay is the longest pause between two tries to write a result.
const maxRecordDelay = time.Minute

// attemptRecord is the result of a finished attempt on its way into the outbox.
type attemptRecord struct {
	delivery delivery
	attempt  attemptResult
	retry    bool
	delay    time.Duration // before the next attempt

	// Of a result that could not be written; protected by Sender.mu.
	pause   time.Duration
	next    time.Time
	writing bool
}

// ChannelHealth hears in the transaction of a result whether a channel delivers (S1-OUT-10).
type ChannelHealth interface {
	ChannelFailed(ctx context.Context, tx *db.Tx, workspaceID *string, channelID, reason string) error
	ChannelWorks(ctx context.Context, tx *db.Tx, workspaceID *string, channelID string) error
}

// SetChannelHealth is called once during wiring.
func (s *Sender) SetChannelHealth(h ChannelHealth) { s.health = h }

func (s *Sender) reportHealth(ctx context.Context, tx *db.Tx, r *attemptRecord) error {
	d := r.delivery
	switch {
	case s.health == nil || r.retry || d.channelID == nil:
		return nil
	case r.attempt.ok:
		return s.health.ChannelWorks(ctx, tx, d.workspaceID, *d.channelID)
	case d.event == "test":
		return nil // whoever pressed the button sees the answer
	}
	return s.health.ChannelFailed(ctx, tx, d.workspaceID, *d.channelID, r.attempt.error)
}

// record writes a result; applied is false when the row changed meanwhile and keeps its new state.
func (s *Sender) record(ctx context.Context, r *attemptRecord) (applied bool, err error) {
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		applied, err = recordAttempt(ctx, tx, r.delivery, r.attempt, r.retry, r.delay)
		if err != nil || !applied {
			return err
		}
		return s.reportHealth(ctx, tx, r)
	})
	return applied, err
}

// remember keeps a result the database refused, so its message is not sent again (S1-OUT-4).
func (s *Sender) remember(r *attemptRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.pause = time.Second
	r.next = s.clock.Now().Add(r.pause)
	s.unrecorded[r.delivery.id] = r
}

// recordLate tries again to write the remembered results whose pause is over.
func (s *Sender) recordLate(ctx context.Context) {
	now := s.clock.Now()
	var ready []*attemptRecord
	s.mu.Lock()
	for _, r := range s.unrecorded {
		if !r.writing && !r.next.After(now) {
			r.writing = true
			ready = append(ready, r)
		}
	}
	s.mu.Unlock()
	if len(ready) == 0 {
		return
	}
	s.inflight.Go(func() {
		for _, r := range ready {
			_, err := s.record(ctx, r)
			s.mu.Lock()
			if err == nil {
				delete(s.unrecorded, r.delivery.id)
			} else {
				r.writing = false
				r.pause = min(2*r.pause, maxRecordDelay)
				r.next = s.clock.Now().Add(r.pause)
			}
			s.mu.Unlock()
			s.logError(ctx, err)
		}
	})
}
