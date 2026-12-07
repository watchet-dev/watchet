// Package module manages the agent's feature modules.
package module

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	"github.com/watchet-dev/watchet/internal/proto"
)

type Sender interface {
	Live(typ string, data any) error
	Durable(typ string, data any) error
	Request(ctx context.Context, typ string, data any) error
	WaitOnline(ctx context.Context) (uint64, error)
}

var ErrOffline = errors.New("hub link offline")

// HubError is an error reply correlated to a request.
type HubError struct{ Code string }

func (e *HubError) Error() string { return "hub request failed: " + e.Code }

type Module struct {
	Name  string
	Start func(context.Context, Sender) error
	// Reload rereads local configuration without stopping the agent.
	Reload func(context.Context) error
	// ApplyConfig must leave the active configuration intact on error.
	ApplyConfig func(json.RawMessage) error
}

type Registry struct {
	mu      sync.Mutex
	frozen  bool
	modules []Module
}

func (r *Registry) Register(m Module) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return errors.New("module registry frozen")
	}
	for _, item := range r.modules {
		if item.Name == m.Name {
			return errors.New("duplicate module")
		}
	}
	names := r.names()
	h := proto.Hello{AgentVersion: "dev", Protocol: proto.ProtocolRange{Min: 1, Max: 1}, Capabilities: append(names, m.Name)}
	if err := h.Validate(); err != nil {
		return err
	}
	r.modules = append(r.modules, m)
	return nil
}

func (r *Registry) Freeze() { r.mu.Lock(); r.frozen = true; r.mu.Unlock() }

func (r *Registry) names() []string {
	names := make([]string, 0, len(r.modules))
	for _, m := range r.modules {
		names = append(names, m.Name)
	}
	return names
}

func (r *Registry) Names() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.names()
}

func (r *Registry) snapshot() []Module {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Module(nil), r.modules...)
}

func (r *Registry) Start(ctx context.Context, s Sender) error {
	r.Freeze()
	for _, m := range r.snapshot() {
		if m.Start != nil {
			if err := m.Start(ctx, s); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Registry) Apply(data json.RawMessage) {
	var config map[string]json.RawMessage
	if err := json.Unmarshal(data, &config); err != nil {
		slog.Warn("invalid module configuration")
		return
	}
	for _, m := range r.snapshot() {
		if raw, ok := config[m.Name]; ok && m.ApplyConfig != nil {
			if err := m.ApplyConfig(raw); err != nil {
				slog.Warn("module configuration rejected", "module", m.Name, "error", err)
			}
		}
	}
}

func (r *Registry) Reload(ctx context.Context) {
	for _, m := range r.snapshot() {
		if m.Reload != nil {
			if err := m.Reload(ctx); err != nil {
				slog.WarnContext(ctx, "module reload failed", "module", m.Name, "error", err)
			}
		}
	}
}
