// Package quota enforces workspace limits and per-user action allowances.
package quota

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
)

const hubChannelLimit = 50

var columnName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Limits is the policy and quota snapshot for a workspace.
type Limits struct {
	WorkspaceID         string         `json:"workspace_id"`
	AllowPrivateTargets bool           `json:"allow_private_targets"`
	AllowHubStorage     bool           `json:"allow_hub_storage"`
	Limits              map[string]int `json:"limits"`
}

// maxLimit is the highest value of a quota without a bound of its own.
const maxLimit = 1000

// Counter counts what a workspace holds of one quota: the number its create path passes to Check.
type Counter func(ctx context.Context, q db.Querier, workspaceID string) (int64, error)

// Service holds the startup quota registry and the shared action limiters.
type Service struct {
	defaults   map[string]int
	most       map[string]int // the highest value of a quota that has one below maxLimit
	columns    []string
	counters   map[string]Counter
	actions    map[string]*ratelimit.Limiter
	invalidate func(string)
	frozen     bool
}

// New registers the built-in channels quota and the test-send and Telegram link actions.
func New(c clock.Clock, invalidate func(string)) *Service {
	actions := make(map[string]*ratelimit.Limiter, 2)
	// channels.link limits the Telegram links a user creates (S9-LNK-1).
	for _, name := range []string{"channels.test", "channels.link"} {
		actions[name] = ratelimit.New(c, ratelimit.Rule{Name: name, Events: 10, Per: time.Minute, Burst: 10}, 4096)
	}
	return &Service{
		defaults: map[string]int{"channels": 10}, columns: []string{"channels"}, counters: map[string]Counter{},
		most: map[string]int{}, actions: actions, invalidate: invalidate,
	}
}

// Register adds a quota backed by the workspace column limit_<column>.
// A migration must supply the column and its default before registration.
func (s *Service) Register(column string, def int) error {
	if s.frozen {
		return errors.New("quota: registry is frozen")
	}
	if _, exists := s.defaults[column]; exists || !columnName.MatchString(column) || def < 0 || def > maxLimit {
		return errors.New("quota: invalid quota registration")
	}
	s.defaults[column] = def
	s.columns = append(s.columns, column)
	slices.Sort(s.columns)
	return nil
}

// RegisterUpTo adds a quota no admin can raise over a value, such as the status pages of a workspace (S21-PG-2).
func (s *Service) RegisterUpTo(column string, def, most int) error {
	if def > most || most > maxLimit {
		return errors.New("quota: invalid quota registration")
	}
	if err := s.Register(column, def); err != nil {
		return err
	}
	s.most[column] = most
	return nil
}

func (s *Service) highest(column string) int {
	if most, ok := s.most[column]; ok {
		return most
	}
	return maxLimit
}

// Count registers how a quota's usage is counted; the feature's create path passes the same count to Check.
func (s *Service) Count(column string, count Counter) error {
	_, registered := s.defaults[column]
	_, counted := s.counters[column]
	if s.frozen || !registered || counted || count == nil {
		return errors.New("quota: invalid counter registration")
	}
	s.counters[column] = count
	return nil
}

// Usage returns what a workspace holds of each counted quota.
func (s *Service) Usage(ctx context.Context, q db.Querier, workspaceID string) (map[string]int64, error) {
	out := make(map[string]int64, len(s.counters))
	for column, count := range s.counters {
		n, err := count(ctx, q, workspaceID)
		if err != nil {
			return nil, fmt.Errorf("quota: count %s: %w", column, err)
		}
		out[column] = n
	}
	return out, nil
}

// Freeze closes quota registration before the app starts.
func (s *Service) Freeze() { s.frozen = true }

// Check enforces the stored quota inside the caller's create transaction.
// An empty workspace ID uses the fixed hub-level channel limit.
func (s *Service) Check(ctx context.Context, tx *db.Tx, workspaceID, column string, current int64) error {
	if _, registered := s.defaults[column]; !registered {
		panic("quota: unregistered quota")
	}
	limit := hubChannelLimit
	if workspaceID != "" || column != "channels" {
		var err error
		limit, err = readLimit(ctx, tx, workspaceID, column)
		if err != nil {
			return err
		}
	}
	if current >= int64(limit) {
		return &httpx.Error{
			Status: http.StatusConflict, Code: "quota_exceeded",
			Message: fmt.Sprintf("limit of %d %s reached", limit, column),
		}
	}
	return nil
}

// Limit reads one registered limit of a workspace, for a quota that is not a count of objects, such as the
// emails of a day (S15-LIM-1).
func (s *Service) Limit(ctx context.Context, q db.Querier, workspaceID, column string) (int, error) {
	if _, registered := s.defaults[column]; !registered {
		panic("quota: unregistered quota")
	}
	return readLimit(ctx, q, workspaceID, column)
}

// AllowAction consumes one user allowance or returns an HTTP rate-limit error.
func (s *Service) AllowAction(userID, action string) error {
	limiter := s.actions[action]
	if limiter == nil {
		panic("quota: unregistered action")
	}
	if ok, retry := limiter.Allow(userID); !ok {
		return &httpx.Error{
			Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many attempts", RetryAfter: retry,
		}
	}
	return nil
}
