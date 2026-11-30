// Package netcheck tracks the hub's connectivity to configured TCP targets.
package netcheck

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// DialContextFunc is the hub-policy TCP dialer.
type DialContextFunc func(context.Context, string, string) (net.Conn, error)

// TargetStatus records the result of the most recent probe to one target.
type TargetStatus struct {
	Target string `json:"target"`
	OK     bool   `json:"ok"`
	Error  string `json:"error"`
}

// Status is the most recent probe result and the current online duration.
type Status struct {
	Online     bool           `json:"online"`
	OnlineForS int64          `json:"online_for_s"`
	CheckedMS  int64          `json:"checked_ms"`
	Targets    []TargetStatus `json:"targets"`
}

// Service owns the connectivity snapshot and the recovery callbacks.
type Service struct {
	clock       clock.Clock
	readTargets func(context.Context) ([]string, error)
	dial        DialContextFunc
	probing     chan struct{}
	mu          sync.RWMutex
	status      Status
	stateSince  time.Time
	onRecovery  []func()
}

// New starts with an online snapshot until the first probe completes.
func New(c clock.Clock, readTargets func(context.Context) ([]string, error), dial DialContextFunc) *Service {
	return &Service{
		clock: c, readTargets: readTargets, dial: dial, probing: make(chan struct{}, 1),
		status: Status{Online: true, Targets: []TargetStatus{}}, stateSince: c.Now(),
	}
}

// Online reports the last known connectivity state.
func (s *Service) Online() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status.Online
}

// OnlineFor returns the duration of the current uninterrupted online state.
func (s *Service) OnlineFor() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.onlineFor()
}

func (s *Service) onlineFor() time.Duration {
	if s.status.Online {
		return s.clock.Now().Sub(s.stateSince)
	}
	return 0
}

// Status returns a snapshot independent of future probes.
func (s *Service) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	status := s.status
	status.Targets = slices.Clone(status.Targets)
	status.OnlineForS = int64(s.onlineFor() / time.Second)
	return status
}

// OnChange registers a callback for transitions from offline to online.
func (s *Service) OnChange(callback func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onRecovery = append(s.onRecovery, callback)
}

// Check reports a network health failure after two continuous minutes offline.
func (s *Service) Check(context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.status.Online && s.clock.Now().Sub(s.stateSince) > 2*time.Minute {
		return errors.New("network offline")
	}
	return nil
}

// Confirm runs an immediate probe and returns the resulting connectivity state.
// A canceled probe or settings read failure preserves the previous state.
func (s *Service) Confirm(ctx context.Context) bool {
	online, _ := s.probe(ctx)
	return online
}

func (s *Service) probe(ctx context.Context) (bool, error) {
	select {
	case s.probing <- struct{}{}:
	case <-ctx.Done():
		return s.Online(), ctx.Err()
	}
	online, callbacks, err := s.probeOnce(ctx)
	<-s.probing
	for _, callback := range callbacks {
		callback()
	}
	return online, err
}

func (s *Service) probeOnce(ctx context.Context) (bool, []func(), error) {
	targets, err := s.readTargets(ctx)
	if err != nil {
		return s.Online(), nil, err
	}
	results := make([]TargetStatus, len(targets))
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Go(func() { results[i] = s.probeTarget(ctx, target) })
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return s.Online(), nil, err
	}
	online := len(results) == 0 || slices.ContainsFunc(results, func(result TargetStatus) bool { return result.OK })
	return online, s.record(online, results), nil
}

func (s *Service) probeTarget(ctx context.Context, target string) TargetStatus {
	ctx, cancel := clock.WithTimeout(ctx, s.clock, 3*time.Second)
	defer cancel()
	conn, err := s.dial(ctx, "tcp", target)
	if conn != nil {
		_ = conn.Close()
	}
	result := TargetStatus{Target: target, OK: err == nil}
	switch {
	case err == nil:
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		result.Error = "connection timed out"
	default:
		result.Error = "connection failed"
	}
	return result
}

func (s *Service) record(online bool, results []TargetStatus) []func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	var callbacks []func()
	if online != s.status.Online {
		s.stateSince = now
		if online {
			callbacks = slices.Clone(s.onRecovery)
		}
	}
	s.status = Status{Online: online, CheckedMS: now.UnixMilli(), Targets: results}
	return callbacks
}
