package apptest

import (
	"context"
	"sync"

	"github.com/watchet-dev/watchet/internal/hub/sites/domain"
)

// Registry stands in for the domain registries of an in-process hub, so no test asks a real one. A name answers
// what the test set and is otherwise not registered.
type Registry struct {
	mu      sync.Mutex
	answers map[string]domain.Result
	asked   map[string]int
}

func newRegistry() *Registry {
	return &Registry{answers: make(map[string]domain.Result), asked: make(map[string]int)}
}

// Lookup answers one name.
func (r *Registry) Lookup(_ context.Context, name string) domain.Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked[name]++
	if answer, found := r.answers[name]; found {
		return answer
	}
	return domain.Result{State: domain.Absent, Source: "rdap"}
}

// Set makes the registry answer name with result.
func (r *Registry) Set(name string, result domain.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[name] = result
}

// Asked counts the lookups of name.
func (r *Registry) Asked(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked[name]
}

// Registry returns the hub's fake domain registry.
func (h *Hub) Registry() *Registry { return h.registry }
