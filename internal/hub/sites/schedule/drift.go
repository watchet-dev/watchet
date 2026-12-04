package schedule

import (
	"sync"
	"time"
)

type driftSample struct {
	at time.Time
	d  time.Duration
}

type driftRing struct {
	mu      sync.Mutex
	samples []driftSample
	next    int
}

func (r *driftRing) add(now time.Time, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	const capacity = 4096
	if len(r.samples) < capacity {
		r.samples = append(r.samples, driftSample{at: now, d: d})
		return
	}
	r.samples[r.next] = driftSample{at: now, d: d}
	r.next = (r.next + 1) % capacity
}

func (r *driftRing) recent(now time.Time) []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	cutoff := now.Add(-10 * time.Minute)
	var samples []time.Duration
	for i := range r.samples {
		sample := r.samples[(r.next+i)%len(r.samples)]
		if !sample.at.Before(cutoff) {
			samples = append(samples, sample.d)
		}
	}
	return samples
}
