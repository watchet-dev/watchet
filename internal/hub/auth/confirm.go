package auth

import (
	"container/list"
	"errors"
	"sync"
	"time"
)

var (
	ErrConfirmRequired = errors.New("confirmation required")
	ErrConfirmInvalid  = errors.New("invalid confirmation")
)

// Confirmation is the identity and operation bound to a single token. TOTPSince is the account's two-factor state
// when the token was given, so a token given for the password alone stops counting once TOTP is on (S18-CNF-1).
type Confirmation struct {
	SessionID, UserID, Action, Target string
	TOTPSince                         int64
}

type confirmation struct {
	binding Confirmation
	hash    [32]byte
	expires time.Time
}

type confirmations struct {
	mu     sync.Mutex
	order  list.List
	byHash map[[32]byte]*list.Element
}

func (c *confirmations) remove(e *list.Element) {
	delete(c.byHash, e.Value.(confirmation).hash)
	c.order.Remove(e)
}

// IssueConfirm issues a five-minute, single-use token for a verified user.
func (s *Service) IssueConfirm(binding Confirmation) (string, int64) {
	token, hash := NewToken("wtc_")
	c := &s.confirms
	c.mu.Lock()
	defer c.mu.Unlock()
	now := s.clock.Now()
	for e := c.order.Front(); e != nil && (c.order.Len() >= 1000 || !now.Before(e.Value.(confirmation).expires)); e = c.order.Front() {
		c.remove(e)
	}
	expires := now.Add(5 * time.Minute)
	c.byHash[hash] = c.order.PushBack(confirmation{binding: binding, hash: hash, expires: expires})
	return token, expires.UnixMilli()
}

// CheckConfirm reports what ConsumeConfirm would, without using the token.
func (s *Service) CheckConfirm(token string, binding Confirmation) error {
	if token == "" {
		return ErrConfirmRequired
	}
	c := &s.confirms
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.byHash[TokenHash(token)]
	if e == nil {
		return ErrConfirmInvalid
	}
	if value := e.Value.(confirmation); value.binding != binding || !s.clock.Now().Before(value.expires) {
		return ErrConfirmInvalid
	}
	return nil
}

// ConsumeConfirm burns a presented token even when its binding does not match.
func (s *Service) ConsumeConfirm(token string, binding Confirmation) error {
	if token == "" {
		return ErrConfirmRequired
	}
	c := &s.confirms
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.byHash[TokenHash(token)]
	if e == nil {
		return ErrConfirmInvalid
	}
	c.remove(e)
	value := e.Value.(confirmation)
	if value.binding != binding || !s.clock.Now().Before(value.expires) {
		return ErrConfirmInvalid
	}
	return nil
}

// DiscardConfirmations removes a user's tokens, limited to one session when supplied.
func (s *Service) DiscardConfirmations(userID, sessionID string) {
	s.discardConfirmations(userID, func(id string) bool { return sessionID == "" || id == sessionID })
}

func (s *Service) discardConfirmations(userID string, matches func(string) bool) {
	c := &s.confirms
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.byHash {
		binding := e.Value.(confirmation).binding
		if binding.UserID == userID && matches(binding.SessionID) {
			c.remove(e)
		}
	}
}
