// Package cmd executes and journals commands issued by the hub.
package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sync"
)

type CommandFunc func(context.Context, json.RawMessage, func(any)) (any, error)

type Recovery int

const (
	Rerun Recovery = iota + 1
	Fail
)

type Spec struct {
	Run      CommandFunc
	Recovery Recovery
	Queue    string
}

type BadArgs string

func (e BadArgs) Error() string { return string(e) }

type recoveryKey struct{}

// WithRecovery marks an invocation resumed from the journal after a restart.
func WithRecovery(ctx context.Context) context.Context {
	return context.WithValue(ctx, recoveryKey{}, true)
}

func Recovered(ctx context.Context) bool { return ctx.Value(recoveryKey{}) == true }

type Registry struct {
	mu     sync.Mutex
	frozen bool
	specs  map[string]Spec
}

var commandName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}\.[a-z][a-z0-9_]{0,31}$`)

func (r *Registry) Register(name string, spec Spec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return errors.New("command registry frozen")
	}
	if !commandName.MatchString(name) || name == "agent.update" || spec.Run == nil || spec.Recovery != Rerun && spec.Recovery != Fail {
		return errors.New("invalid command registration")
	}
	if r.specs == nil {
		r.specs = make(map[string]Spec)
	}
	if _, ok := r.specs[name]; ok {
		return errors.New("duplicate command")
	}
	r.specs[name] = spec
	return nil
}

func (r *Registry) freeze() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.frozen = true
}
