// Package dashboard serves the workspace summary: open problems, recent deliveries, notices, limits and usage, and the
// values of keys that features register.
package dashboard

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
)

const (
	problemLimit  = 50
	recentLimit   = 20
	keyTimeout    = 2 * time.Second
	summaryAction = "dashboard.read"
)

var (
	keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	reserved   = []string{"problems", "recent", "notices", "workspace", "usage"}
)

// Func returns one key's value for a workspace.
type Func func(ctx context.Context, workspaceID string) (any, error)

// Registry holds the registered summary keys.
type Registry struct {
	db     *db.DB
	clock  clock.Clock
	log    *slog.Logger
	engine *alerting.Engine
	quota  *quota.Service
	keys   []string
	funcs  map[string]Func
	frozen bool
}

// New creates an empty registry.
func New(d *db.DB, c clock.Clock, log *slog.Logger, engine *alerting.Engine, q *quota.Service) *Registry {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Registry{db: d, clock: c, log: log, engine: engine, quota: q, funcs: make(map[string]Func)}
}

// Register adds a summary key before Freeze.
func (r *Registry) Register(key string, f Func) error {
	_, duplicate := r.funcs[key]
	if r.frozen || f == nil || duplicate || !keyPattern.MatchString(key) || slices.Contains(reserved, key) {
		return errors.New("dashboard: invalid key registration")
	}
	r.funcs[key] = f
	r.keys = append(r.keys, key)
	return nil
}

// Freeze closes registration.
func (r *Registry) Freeze() { r.frozen = true }

// RegisterRoutes adds route 59 and its action.
func (r *Registry) RegisterRoutes(router *httpx.Router, authz *access.Service) error {
	if err := authz.RegisterAction(access.Action{Name: summaryAction, Policy: access.Member, Workspace: true}); err != nil {
		return err
	}
	router.Workspace("/api/watchet/w/{ws}").Handle("GET /dashboard/summary", access.Member, r.summary,
		httpx.Open("Counts of a workspace: what is up, what is not, open incidents"))
	return nil
}

type workspaceView struct {
	AllowPrivateTargets bool           `json:"allow_private_targets"`
	Limits              map[string]int `json:"limits"`
}

func (r *Registry) summary(w http.ResponseWriter, req *http.Request) error {
	ctx := req.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	q := r.db.Reader()
	problems, err := alerting.Problems(ctx, q, ws.ID, problemLimit)
	if err != nil {
		return err
	}
	recent, err := alerting.RecentDeliveries(ctx, q, ws.ID, recentLimit)
	if err != nil {
		return err
	}
	notices, err := r.engine.Notices(ctx, q, ws.ID, r.clock.Now().Add(-alerting.NoticeWindow))
	if err != nil {
		return err
	}
	limits, err := r.quota.Read(ctx, q, ws.ID)
	if err != nil {
		return err
	}
	usage, err := r.quota.Usage(ctx, q, ws.ID)
	if err != nil {
		return err
	}
	out := map[string]any{
		"problems": problems, "recent": recent, "notices": notices,
		"workspace": workspaceView{AllowPrivateTargets: limits.AllowPrivateTargets, Limits: limits.Limits},
		"usage":     usage,
	}
	for key, value := range r.values(ctx, ws.ID) {
		out[key] = value
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// values runs every registered key in parallel; a failing or slow key yields null.
func (r *Registry) values(ctx context.Context, workspaceID string) map[string]any {
	out := make(map[string]any, len(r.keys))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, key := range r.keys {
		f := r.funcs[key]
		wg.Go(func() {
			value := r.run(ctx, key, f, workspaceID)
			mu.Lock()
			out[key] = value
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

func (r *Registry) run(ctx context.Context, key string, f Func, workspaceID string) any {
	ctx, cancel := clock.WithTimeout(ctx, r.clock, keyTimeout)
	defer cancel()
	type result struct {
		value any
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := f(ctx, workspaceID)
		done <- result{value, err}
	}()
	select {
	case res := <-done:
		if res.err != nil {
			r.log.WarnContext(ctx, "dashboard key failed", "key", key, "error", res.err)
			return nil
		}
		return res.value
	case <-ctx.Done():
		r.log.WarnContext(ctx, "dashboard key timed out", "key", key)
		return nil
	}
}
