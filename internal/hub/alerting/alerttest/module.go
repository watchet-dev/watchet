// Package alerttest is a test-only app module: a source "test" with alert kinds and routes that call the
// alert engine inside one write transaction together with a row of a test table. The release binary links it
// only under the alerttest build tag.
package alerttest

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

const (
	// SourceType is the alert source the module registers.
	SourceType = "test"
)

// Kinds registered by the module.
var kinds = []alerting.KindSpec{
	{Name: "test_down", SourceType: SourceType, Severity: alerting.Warning, DefaultOn: true},
	{Name: "test_point", SourceType: SourceType, Severity: alerting.Info, Point: true, DefaultOn: true},
	{Name: "test_notice", SourceType: SourceType, Severity: alerting.Info, Point: true, DefaultOn: true, Mandatory: true},
}

// Module implements app.Module.
type Module struct {
	app      *app.App
	resolver *resolver
}

// New returns the test source module.
func New() *Module {
	return &Module{resolver: &resolver{muted: map[string]time.Time{}, channels: map[string][]string{}}}
}

// Name implements app.Module.
func (*Module) Name() string { return "alerttest" }

// Register adds the source, its kinds and the routes.
func (m *Module) Register(a *app.App, r *httpx.Router) error {
	m.app = a
	if err := a.Alerting.RegisterSource(SourceType, m.resolver); err != nil {
		return err
	}
	for _, k := range kinds {
		if err := a.Alerting.RegisterKind(k); err != nil {
			return err
		}
	}
	ws := r.Workspace("/api/watchet/w/{ws}")
	for _, action := range []string{"open", "resolve", "notify"} {
		ws.Handle("POST /t-alert/"+action, access.Developer, m.call(action))
	}
	ws.Handle("POST /t-alert/config", access.Developer, m.configure)
	r.Handle("POST /api/watchet/t-alert/maintenance", access.Admin, m.runMaintenance)
	return nil
}

func (m *Module) runMaintenance(w http.ResponseWriter, r *http.Request) error {
	if err := m.app.Jobs.RunNow(r.Context(), "maintenance_hourly"); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Start creates the test table.
func (m *Module) Start(ctx context.Context) error {
	return m.app.DB.Write(ctx, func(tx *db.Tx) error { return createTable(ctx, tx) })
}

// Stop implements app.Module.
func (*Module) Stop(context.Context) error { return nil }

type request struct {
	SourceID string  `json:"source_id"`
	DetailID string  `json:"detail_id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Severity string  `json:"severity"`
	Reason   string  `json:"reason"`
	Value    float64 `json:"value"`
}

func (request) Validate() httpx.FieldErrors { return nil }

func (m *Module) call(action string) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpx.Decode[request](r)
		if err != nil {
			return err
		}
		ctx := r.Context()
		ws, _, _ := access.WorkspaceFrom(ctx)
		event := alerting.Event{
			WorkspaceID: ws.ID, SourceType: SourceType, SourceID: body.SourceID, DetailID: body.DetailID,
			SourceName: body.Name, Kind: body.Kind, Severity: alerting.Severity(body.Severity),
			Reason: body.Reason, Value: body.Value, URL: "/w/" + ws.Slug + "/test/" + body.SourceID,
		}
		failAfter := r.URL.Query().Get("fail_after") == "1"
		err = m.app.DB.Write(ctx, func(tx *db.Tx) error {
			if err := insertRow(ctx, tx, db.NewID(m.app.Clock), body.SourceID, action); err != nil {
				return err
			}
			switch action {
			case "open":
				err = m.app.Alerting.Open(ctx, tx, event)
			case "resolve":
				err = m.app.Alerting.Resolve(ctx, tx, event)
			default:
				err = m.app.Alerting.Notify(ctx, tx, event)
			}
			if err != nil {
				return err
			}
			if failAfter {
				return &httpx.Error{Status: http.StatusInternalServerError, Code: "internal", Message: "fail_after"}
			}
			return nil
		})
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

type configRequest struct {
	SourceID     string   `json:"source_id"`
	MutedUntilMS int64    `json:"muted_until_ms"`
	ChannelIDs   []string `json:"channel_ids"`
}

func (configRequest) Validate() httpx.FieldErrors { return nil }

func (m *Module) configure(w http.ResponseWriter, r *http.Request) error {
	body, err := httpx.Decode[configRequest](r)
	if err != nil {
		return err
	}
	m.resolver.set(body.SourceID, time.UnixMilli(body.MutedUntilMS), body.ChannelIDs)
	return httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type resolver struct {
	mu       sync.Mutex
	muted    map[string]time.Time
	channels map[string][]string
}

func (r *resolver) set(id string, until time.Time, channels []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.muted[id] = until
	r.channels[id] = channels
}

func (r *resolver) Channels(_ context.Context, id string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.channels[id]...), nil
}

func (r *resolver) MutedUntil(_ context.Context, id string) (time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.muted[id], nil
}

// Mute extends a test source's mute, as a module's own mute would (S16-TG-4).
func (r *resolver) Mute(_ context.Context, _ *db.Tx, _, id string, until time.Time, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if until.After(r.muted[id]) {
		r.muted[id] = until
	}
	return nil
}

func (r *resolver) Exists(context.Context, db.Querier, string, string) (bool, error) {
	return true, nil
}
