package metrics

import "time"

type queuedSample struct {
	sample Sample
	seq    uint64
}

type ring struct {
	samples []queuedSample
	start   int
	size    int
}

func bufferCapacity(buffer time.Duration, sampleInterval int) int {
	interval := time.Duration(sampleInterval) * time.Second
	return min(4320, int((buffer+interval-1)/interval))
}

func (r *ring) at(i int) *queuedSample {
	return &r.samples[(r.start+i)%len(r.samples)]
}

func (r *ring) push(sample queuedSample) bool {
	full := r.size == len(r.samples)
	if full {
		*r.at(0) = sample
		r.start = (r.start + 1) % len(r.samples)
	} else {
		*r.at(r.size) = sample
		r.size++
	}
	return full
}

func (r *ring) resize(capacity int) int {
	if capacity == len(r.samples) {
		return 0
	}
	keep := min(r.size, capacity)
	dropped := r.size - keep
	samples := make([]queuedSample, capacity)
	for i := range keep {
		samples[i] = *r.at(i + dropped)
	}
	*r = ring{samples: samples, size: keep}
	return dropped
}

func (r *ring) remove(ts map[int64]struct{}) {
	var keep int
	for i := range r.size {
		item := r.at(i)
		if _, drop := ts[item.sample.TS]; !drop {
			*r.at(keep) = *item
			keep++
		}
	}
	for i := keep; i < r.size; i++ {
		*r.at(i) = queuedSample{}
	}
	r.size = keep
}
