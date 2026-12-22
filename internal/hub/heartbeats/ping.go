package heartbeats

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
)

const (
	machineKind      = "heartbeat"
	pingBodyLimit    = 64 << 10
	excerptLimit     = 500
	ridLimit         = 64
	redeliveryWindow = 15 * time.Second
)

var errRefused = errors.New("ping refused")

type pingContextKey struct{}

func refused() error {
	return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
}

// registerPing serves the three ping routes on every configured host (S10-PING-1).
func (s *Service) registerPing(a *access.Service, r *httpx.Router) error {
	if err := a.RegisterMachineAuth(machineKind, s.authenticate); err != nil {
		return err
	}
	policy := access.Machine(machineKind)
	opts := []httpx.RouteOption{httpx.Hosts(httpx.AnyHost), httpx.RawBody(), httpx.BodyLimit(pingBodyLimit)}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for suffix, kind := range map[string]string{"": kindSuccess, "/start": kindStart, "/fail": kindFail} {
			r.Handle(method+" /ping/{token}"+suffix, policy, s.pingHandler(kind), opts...)
		}
		// Any other path under a ping URL (a typo such as /fial) is refused like an unknown token, so the job's
		// curl -f fails instead of getting the SPA page.
		r.Handle(method+" /ping/{token}/{rest...}", policy, func(http.ResponseWriter, *http.Request) error {
			return refused()
		}, opts...)
	}
	return nil
}

// authenticate charges the rate limits and looks the token up by its hash; every refusal looks the same (S10-PING-2,
// S10-PING-3).
func (s *Service) authenticate(r *http.Request) (access.Principal, func(), error) {
	if ok, retry := s.ipLimit.Allow(ratelimit.IPKey(httpx.ClientIP(r.Context()))); !ok {
		return access.Principal{}, nil, limited(retry)
	}
	hash := sha256.Sum256([]byte(r.PathValue("token")))
	if ok, retry := s.tokenLimit.Allow(hex.EncodeToString(hash[:])); !ok {
		return access.Principal{}, nil, limited(retry)
	}
	if _, ok := runID(r); !ok {
		return access.Principal{}, nil, &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid rid"}
	}
	target, err := lookupToken(r.Context(), s.db.Reader(), hash[:])
	if errors.Is(err, db.ErrNotFound) || err == nil && !target.active {
		return access.Principal{}, nil, refused()
	}
	if err != nil {
		return access.Principal{}, nil, err
	}
	// The router's machine authenticator runs synchronously and carries this context into the handler.
	*r = *r.WithContext(context.WithValue(r.Context(), pingContextKey{}, target))
	return access.Principal{Machine: machineKind}, nil, nil
}

func limited(retry time.Duration) error {
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many requests", RetryAfter: retry}
}

// runID returns the optional run ID of a ping and whether it is acceptable (S10-PING-5).
func runID(r *http.Request) (string, bool) {
	values, present := r.URL.Query()["rid"]
	if !present {
		return "", true
	}
	if len(values) != 1 || values[0] == "" || len(values[0]) > ridLimit {
		return "", false
	}
	for _, c := range values[0] {
		if !ridChar(c) {
			return "", false
		}
	}
	return values[0], true
}

func ridChar(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-'
}

// excerpt keeps the first bytes of a body as valid UTF-8 without control characters but newline and tab
// (S10-PING-4).
func excerpt(body []byte) string {
	text := strings.ToValidUTF8(string(body[:min(len(body), excerptLimit+utf8.UTFMax)]), "�")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
	for len(text) > excerptLimit {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	return strings.TrimSpace(text)
}

func (s *Service) pingHandler(kind string) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		target, _ := ctx.Value(pingContextKey{}).(pingTarget)
		body, err := io.ReadAll(r.Body)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "request body is too large"}
		}
		if err != nil {
			return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid request"}
		}
		p := Ping{Kind: kind, IP: httpx.ClientIP(ctx).String()}
		p.RID, _ = runID(r)
		if kind != kindStart {
			p.Body = excerpt(body)
		}
		err = s.db.Write(ctx, func(tx *db.Tx) error { return s.record(ctx, tx, target, p) })
		if errors.Is(err, errRefused) {
			return refused()
		}
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, err = io.WriteString(w, "OK\n")
		return err
	}
}

// record applies an accepted ping once; a redelivery changes nothing (S10-PING-5, S10-PING-6). The token is
// looked up again in the transaction, so a ping read before a regenerate or a suspension commits is refused after
// it (S10-HB-3).
func (s *Service) record(ctx context.Context, tx *db.Tx, target pingTarget, p Ping) error {
	current, err := lookupToken(ctx, tx, target.hash)
	if errors.Is(err, db.ErrNotFound) || err == nil && (current.id != target.id || !current.active) {
		return errRefused
	}
	if err != nil {
		return err
	}
	h, err := readHeartbeat(ctx, tx, target.workspace, target.id)
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	if again, err := redelivered(ctx, tx, h.ID, p.Kind, p.RID, now); err != nil || again {
		return err
	}
	p.TSMS = now
	duration, c := applyPing(&h, p.Kind, p.Body, now)
	p.DurationMS = duration
	if err := insertPing(ctx, tx, h.ID, p); err != nil {
		return err
	}
	limit := maxPings
	if s.db.DiskLow() {
		limit = maxPingsLow
	}
	if err := dropOldestPing(ctx, tx, h.ID, limit); err != nil {
		return err
	}
	return s.commit(ctx, tx, h, c)
}
