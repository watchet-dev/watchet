package hostmetrics

import "github.com/watchet-dev/watchet/internal/hub/db"

type statePublication struct {
	version uint64
	entries map[string]latestObservation
}

// The database serializes transactions, but commit callbacks run in their callers.
// Keep the next live publication separate from the readable cache so a later
// deletion or rotation can invalidate it even if its callback runs first.
func (s *Service) publishStateAfterCommit(tx *db.Tx, working map[string]latestObservation) {
	s.mu.Lock()
	s.stateVersion++
	next := &statePublication{s.stateVersion, working}
	s.pending = next
	s.mu.Unlock()
	tx.AfterCommit(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for id, value := range next.entries {
			value.version = next.version
			s.latest[id] = value
		}
		if s.pending == next {
			s.pending = nil
		}
	})
}

func (s *Service) removeStateAfterCommit(tx *db.Tx, id string) {
	s.mu.Lock()
	s.stateVersion++
	version := s.stateVersion
	s.mu.Unlock()
	tx.AfterCommit(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if value, ok := s.latest[id]; ok && value.version < version {
			delete(s.latest, id)
		}
		if s.pending != nil && s.pending.version < version {
			delete(s.pending.entries, id)
		}
	})
}
