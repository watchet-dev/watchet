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
	Limits              map[string]int `json:"limits"`
}

// Service holds the startup quota registry and the shared action limiters.
type Service struct {
	defaults   map[string]int
	columns    []string
	actions    map[string]*ratelimit.Limiter
	invalidate func(string)
	frozen     bool
}

// New registers the built-in channels quota and test-send action.
func New(c clock.Clock, invalidate func(string)) *Service {
	rule := ratelimit.Rule{Name: "channels.test", Events: 10, Per: time.Minute, Burst: 10}
	return &Service{
		defaults: map[string]int{"channels": 10}, columns: []string{"channels"},
		actions: map[string]*ratelimit.Limiter{rule.Name: ratelimit.New(c, rule, 4096)}, invalidate: invalidate,
	}
}

// Register adds a quota backed by the workspace column limit_<column>.
// A migration must supply the column and its default before registration.
func (s *Service) Register(column string, def int) error {
	if s.frozen {
		return errors.New("quota: registry is frozen")
	}
	if _, exists := s.defaults[column]; exists || !columnName.MatchString(column) || def < 0 || def > 1000 {
		return errors.New("quota: invalid quota registration")
	}
	s.defaults[column] = def
	s.columns = append(s.columns, column)
	slices.Sort(s.columns)
	return nil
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
