package auth

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

// sessionTouch is a use of a session, or of an API token.
type sessionTouch struct {
	id, userID string
	token      bool
	at         time.Time
}

func (s *Service) initTouch() {
	s.touch = db.NewBatcher(s.db, db.BatcherOptions{
		Name: "session_touch", FlushEvery: 10 * time.Second, MaxRows: 500, QueueCap: 1000, Low: true,
	}, func(tx *db.Tx, rows []sessionTouch) error {
		for _, row := range rows {
			var err error
			if row.token {
				err = touchAPIToken(tx.Context(), tx, row.id, row.at)
			} else {
				err = touchSession(tx.Context(), tx, row.userID, row.id, row.at)
			}
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return err
			}
		}
		return nil
	})
}

// Start runs the session activity batcher.
func (s *Service) Start(ctx context.Context) { s.touch.Start(ctx) }

// Stop drains the activity batcher.
func (s *Service) Stop(ctx context.Context) error { return s.touch.Stop(ctx) }

// NewSession creates a session inside the caller's transaction and caps active sessions.
func (s *Service) NewSession(ctx context.Context, tx *db.Tx, userID string, ip netip.Addr, agent string) (Session, string, error) {
	token, hash := NewToken("wts_")
	now := tx.Now()
	session := Session{
		ID: db.NewID(s.clock), UserID: userID, UserAgent: cleanAgent(agent),
		CreatedMS: now.UnixMilli(), LastSeenMS: now.UnixMilli(),
		IdleExpiresMS: now.Add(sessionIdle).UnixMilli(), ExpiresMS: now.Add(sessionAbsolute).UnixMilli(),
	}
	if ip.IsValid() {
		session.IP = ip.WithZone("").Unmap().String()
	}
	if err := CreateSession(ctx, tx, NewSession{ID: session.ID, UserID: userID, TokenHash: hash, IP: session.IP, UserAgent: session.UserAgent}); err != nil {
		return Session{}, "", err
	}
	revoked, err := trimSessions(ctx, tx, userID, session.ID)
	if err != nil {
		return Session{}, "", err
	}
	tx.AfterCommit(func() {
		for _, id := range revoked {
			s.DiscardConfirmations(userID, id)
		}
	})
	return session, token, nil
}

func cleanAgent(agent string) string {
	var out strings.Builder
	for _, c := range agent {
		if unicode.IsControl(c) {
			continue
		}
		if out.Len()+utf8.RuneLen(c) > 256 {
			break
		}
		out.WriteRune(c)
	}
	return out.String()
}

// Resolve reads the session and account together and queues activity when due.
func (s *Service) Resolve(ctx context.Context, token string) (Session, users.User, error) {
	now := s.clock.Now()
	session, user, err := activeByToken(ctx, s.db.Reader(), TokenHash(token), now.UnixMilli())
	if err != nil {
		return Session{}, users.User{}, err
	}
	if now.UnixMilli()-session.LastSeenMS >= touchEvery.Milliseconds() {
		s.enqueueTouch(ctx, sessionTouch{id: session.ID, userID: session.UserID, at: now})
	}
	return session, user, nil
}

func (s *Service) enqueueTouch(ctx context.Context, touch sessionTouch) {
	if _, exists := s.touching.LoadOrStore(touch.id, struct{}{}); exists {
		return
	}
	complete := func(err error) {
		s.touching.Delete(touch.id)
		if err != nil {
			s.log.DebugContext(ctx, "session touch dropped", "error", err)
		}
	}
	if err := s.touch.Add(touch, complete); err != nil {
		complete(err)
	}
}

// Revoke invalidates one active session and removes its confirmations on commit.
func (s *Service) Revoke(ctx context.Context, tx *db.Tx, userID, id string) error {
	if err := RevokeSession(ctx, tx, userID, id); err != nil {
		return err
	}
	tx.AfterCommit(func() { s.DiscardConfirmations(userID, id) })
	return nil
}

// RevokeAll invalidates a user's sessions other than an optional current session.
func (s *Service) RevokeAll(ctx context.Context, tx *db.Tx, userID, except string) (int64, error) {
	n, err := revokeSessions(ctx, tx, userID, except)
	if err != nil {
		return 0, err
	}
	tx.AfterCommit(func() { s.discardConfirmations(userID, func(id string) bool { return id != except }) })
	return n, nil
}
