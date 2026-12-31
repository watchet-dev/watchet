package auth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

const (
	// APITokenPrefix starts every API token.
	APITokenPrefix = "wtp_"
	// MaxAPITokens is how many working tokens a member may have in one workspace (S26-TOK-3).
	MaxAPITokens = 5
	// touchEvery is how often the last use of a session or a token is written.
	touchEvery = 5 * time.Minute
)

// ErrAPITokenLimit refuses one more token of a member who has MaxAPITokens.
var ErrAPITokenLimit = errors.New("too many API tokens")

// APIToken lets a script act for its owner in one workspace: it reads, and changes what Permissions name. It never
// changes after its creation.
type APIToken struct {
	ID, WorkspaceID, UserID, Name string
	Permissions                   []string
	CanDelete                     bool
	CreatedMS                     int64
	ExpiresMS, LastUsedMS         *int64
}

// Allows reports whether the token carries a permission key.
func (t APIToken) Allows(key string) bool { return slices.Contains(t.Permissions, key) }

// NewAPIToken stores a token inside the caller's transaction and returns its secret, which is kept nowhere.
func (s *Service) NewAPIToken(ctx context.Context, tx *db.Tx, t APIToken, lifetime time.Duration) (APIToken, string, error) {
	now := tx.Now()
	n, err := countAPITokens(ctx, tx, t.WorkspaceID, t.UserID, now.UnixMilli())
	if err != nil {
		return APIToken{}, "", err
	}
	if n >= MaxAPITokens {
		return APIToken{}, "", ErrAPITokenLimit
	}
	t.ID, t.CreatedMS = db.NewID(s.clock), now.UnixMilli()
	if lifetime > 0 {
		expires := now.Add(lifetime).UnixMilli()
		t.ExpiresMS = &expires
	}
	secret, hash := NewToken(APITokenPrefix)
	return t, secret, insertAPIToken(ctx, tx, t, hash)
}

// ResolveAPIToken finds the token and the account behind a secret, charges the token's request limit and records the
// use. An unknown or expired token and one of a disabled account are db.ErrNotFound.
func (s *Service) ResolveAPIToken(ctx context.Context, secret string) (APIToken, users.User, error) {
	if !strings.HasPrefix(secret, APITokenPrefix) {
		return APIToken{}, users.User{}, db.ErrNotFound
	}
	now := s.clock.Now()
	token, err := apiTokenByHash(ctx, s.db.Reader(), TokenHash(secret), now.UnixMilli())
	if err != nil {
		return APIToken{}, users.User{}, err
	}
	user, err := users.ByID(ctx, s.db.Reader(), token.UserID)
	if err != nil {
		return APIToken{}, users.User{}, err
	}
	if user.Disabled {
		return APIToken{}, users.User{}, db.ErrNotFound
	}
	if ok, wait := s.limits.apiToken.Allow(token.ID); !ok {
		return APIToken{}, users.User{}, RateLimited{wait}
	}
	if token.LastUsedMS == nil || now.UnixMilli()-*token.LastUsedMS >= touchEvery.Milliseconds() {
		s.enqueueTouch(ctx, sessionTouch{id: token.ID, token: true, at: now})
	}
	return token, user, nil
}
