package backups

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	readTokenLifetime = time.Hour
	// readTokenLongest is how long a token lives that restic keeps reading with: a large dump takes hours to download.
	readTokenLongest = 24 * time.Hour
	tokenRecheck     = 30 * time.Second
	readTokenPrefix  = "wtr_"
)

type readScopeKey struct{}

type readGrant struct {
	repo               repoStorage
	id                 string
	expiresMS          int64
	asOfMS, lastUsedMS *int64
	hash               []byte
	allowed            bool
}

// IssuedReadToken is returned once to the issuer. Only its digest goes to the database.
type IssuedReadToken struct {
	Username  string `json:"username"`
	Token     string `json:"token"`
	ExpiresMS int64  `json:"expires_ms"`
	AsOfMS    *int64 `json:"as_of_ms"`
}

func mintReadToken(ctx context.Context, tx *db.Tx, c clock.Clock, repoID string, userID *string, asOf *int64) (IssuedReadToken, error) {
	now := tx.Now()
	id := db.NewID(c)
	raw, hash := auth.NewToken(readTokenPrefix)
	expires := now.Add(readTokenLifetime).UnixMilli()
	if err := insertReadToken(ctx, tx, id, repoID, userID, hash[:], now.UnixMilli(), expires, asOf); err != nil {
		return IssuedReadToken{}, err
	}
	return IssuedReadToken{Username: "read-" + id, Token: raw, ExpiresMS: expires, AsOfMS: asOf}, nil
}

func (s *Storage) authenticateRead(r *http.Request, user, password string) (access.Principal, func(), error) {
	id := strings.TrimPrefix(user, "read-")
	if _, err := ulid.ParseStrict(id); err != nil || len(password) != 47 || !strings.HasPrefix(password, readTokenPrefix) {
		return access.Principal{}, nil, basicRequired
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(password[len(readTokenPrefix):]); err != nil {
		return access.Principal{}, nil, basicRequired
	}
	digest := auth.TokenHash(password)
	now := s.clock.Now()
	grant, err := resolveReadGrant(r.Context(), s.db.Reader(), id)
	if err != nil || !grant.valid(digest, now) {
		return access.Principal{}, nil, basicRequired
	}
	if grant.repo.server != r.PathValue("server") || !validRepositoryServer(grant.repo.server) {
		return access.Principal{}, nil, forbiddenStorage
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return access.Principal{}, nil, forbiddenStorage
	}
	release, err := s.acquire(readPlaces(r.Method, "read-"+id, grant.repo.workspace))
	if err != nil {
		return access.Principal{}, nil, err
	}
	ctx, cancel := clock.WithTimeout(r.Context(), s.clock, min(storageDeadline, time.UnixMilli(grant.expiresMS).Sub(now)))
	if grant.lastUsedMS == nil || *grant.lastUsedMS <= now.Add(-time.Minute).UnixMilli() {
		// The timestamp is advisory and must never prevent reading a repository.
		_ = s.db.WriteLow(ctx, func(tx *db.Tx) error { return touchReadToken(ctx, tx, id, tx.Now()) })
	}
	*r = *r.WithContext(context.WithValue(ctx, readScopeKey{}, grant))
	ticker := s.clock.NewTicker(tokenRecheck)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C():
				current, err := resolveReadGrant(ctx, s.db.Reader(), id)
				if err != nil || !current.valid(digest, s.clock.Now()) || current.repo.id != grant.repo.id {
					cancel()
					return
				}
			}
		}
	}()
	return access.Principal{Machine: "restic"}, func() {
		cancel()
		release()
	}, nil
}

func (g readGrant) valid(hash [32]byte, now time.Time) bool {
	return subtle.ConstantTimeCompare(g.hash, hash[:]) == 1 && g.allowed && g.expiresMS > now.UnixMilli()
}

func readScope(ctx context.Context) (readGrant, bool) {
	value, ok := ctx.Value(readScopeKey{}).(readGrant)
	return value, ok
}

// PruneReadTokens deletes token rows expired beyond the audit window.
func (s *Storage) PruneReadTokens(ctx context.Context, now time.Time) error {
	return s.pruneChunks(ctx, pruneReadTokens, now.UTC().AddDate(0, 0, -30).UnixMilli())
}
