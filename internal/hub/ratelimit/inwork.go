package ratelimit

import (
	"net/netip"
	"sync"
)

// InWork limits the unfinished requests of an address, of an IPv6 network and of the hub, so that requests whose body
// never arrives cannot fill the memory. A Limiter counts requests over time and does not see how long one lasts.
type InWork struct {
	address, network, hub int

	mu    sync.Mutex
	total int
	keys  map[string]int
}

// NewInWork allows this many requests at once per IPKey, per NetKey and in all.
func NewInWork(address, network, hub int) *InWork {
	return &InWork{address: address, network: network, hub: hub, keys: make(map[string]int)}
}

// Enter counts one more request of an address, or refuses it. The caller runs leave when the request is done.
func (w *InWork) Enter(ip netip.Addr) (leave func(), ok bool) {
	limits := map[string]int{IPKey(ip): w.address}
	if key, ok := NetKey(ip); ok {
		limits[key] = w.network
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.total >= w.hub {
		return nil, false
	}
	for key, limit := range limits {
		if w.keys[key] >= limit {
			return nil, false
		}
	}
	w.total++
	for key := range limits {
		w.keys[key]++
	}
	return sync.OnceFunc(func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.total--
		for key := range limits {
			if w.keys[key]--; w.keys[key] == 0 {
				delete(w.keys, key)
			}
		}
	}), true
}
