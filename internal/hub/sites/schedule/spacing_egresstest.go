//go:build egresstest

package schedule

import "time"

// TestStartSpacing returns the smallest gap between recorded scheduled starts.
func TestStartSpacing(s *Scheduler) time.Duration {
	s.drift.mu.Lock()
	defer s.drift.mu.Unlock()
	records := s.drift.samples
	var minimum time.Duration
	for i := 1; i < len(records); i++ {
		prev := records[(s.drift.next+i-1)%len(records)].at
		next := records[(s.drift.next+i)%len(records)].at
		if gap := next.Sub(prev); i == 1 || gap < minimum {
			minimum = gap
		}
	}
	return minimum
}
