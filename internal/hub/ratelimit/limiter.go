// Package ratelimit provides bounded, keyed token buckets.
package ratelimit

import (
	"container/list"
	"math"
	"math/bits"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// Rule sets the refill rate and burst of a bucket.
type Rule struct {
	Name   string
	Events int
	Per    time.Duration
	Burst  int
}

type bucket struct {
	key      string
	tokens   uint64
	credit   uint64
	refilled time.Time
}

// Limiter maintains token buckets in least-recently-used order.
type Limiter struct {
	name     string
	rejected atomic.Uint64
	mu       sync.Mutex
	clock    clock.Clock
	events   uint64
	per      uint64
	burst    uint64
	maxKeys  int
	swept    time.Time
	buckets  map[string]*list.Element
	lru      list.List
}

// New creates a limiter. A zero burst defaults to Events.
func New(c clock.Clock, r Rule, maxKeys int) *Limiter {
	if r.Burst == 0 {
		r.Burst = r.Events
	}
	if r.Events <= 0 || r.Per <= 0 || r.Burst <= 0 || maxKeys <= 0 {
		panic("ratelimit: invalid rule or capacity")
	}
	return &Limiter{
		name: r.Name, clock: c, maxKeys: maxKeys, swept: c.Now(), buckets: make(map[string]*list.Element),
		events: uint64(max(0, r.Events)), per: uint64(max(0, r.Per)), burst: uint64(max(0, r.Burst)),
	}
}

// Allow consumes a token when one is available.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.get(key, l.clock.Now())
	if b.tokens > 0 {
		b.tokens--
		return true, 0
	}
	l.rejected.Add(1)
	return false, l.retry(b.credit)
}

// Check reports whether Allow would succeed without consuming a token.
func (l *Limiter) Check(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	item := l.buckets[key]
	if item == nil {
		return true, 0
	}
	b := item.Value.(*bucket)
	l.refill(b, l.clock.Now())
	l.lru.MoveToFront(item)
	if b.tokens > 0 {
		return true, 0
	}
	l.rejected.Add(1)
	return false, l.retry(b.credit)
}

// Charge spends one token or the remaining balance, whichever is smaller.
func (l *Limiter) Charge(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.get(key, l.clock.Now())
	if b.tokens == 0 {
		b.credit = 0
	} else {
		b.tokens--
	}
}

// Refund returns a token taken by Allow, never above the burst. A bucket full again is dropped, as a new one is the
// same: a returned attempt takes no place from another key.
func (l *Limiter) Refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	item := l.buckets[key]
	if item == nil {
		return
	}
	b := item.Value.(*bucket)
	l.refill(b, l.clock.Now())
	if b.tokens < l.burst {
		b.tokens++
	}
	if b.tokens == l.burst {
		l.remove(item)
	}
}

// Reset restores a key's full allowance.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if item := l.buckets[key]; item != nil {
		l.remove(item)
	}
}

func (l *Limiter) get(key string, now time.Time) *bucket {
	if now.Sub(l.swept) >= time.Minute {
		l.sweep(now)
	}
	if item := l.buckets[key]; item != nil {
		b := item.Value.(*bucket)
		l.refill(b, now)
		l.lru.MoveToFront(item)
		return b
	}
	if len(l.buckets) == l.maxKeys {
		l.remove(l.lru.Back())
	}
	b := &bucket{key: key, tokens: l.burst, refilled: now}
	l.buckets[key] = l.lru.PushFront(b)
	return b
}

func (l *Limiter) remove(item *list.Element) {
	delete(l.buckets, item.Value.(*bucket).key)
	l.lru.Remove(item)
}

func (l *Limiter) sweep(now time.Time) {
	for _, item := range l.buckets {
		b := item.Value.(*bucket)
		l.refill(b, now)
		if b.tokens == l.burst {
			l.remove(item)
		}
	}
	l.swept = now
}

func (l *Limiter) refill(b *bucket, now time.Time) {
	elapsed := now.Sub(b.refilled)
	if elapsed <= 0 {
		return
	}
	// A token costs Per units. Each elapsed nanosecond earns Events units.
	hi, lo := bits.Mul64(uint64(elapsed), l.events)
	lo, carry := bits.Add64(lo, b.credit, 0)
	hi += carry
	b.refilled = now
	if hi < l.per {
		tokens, credit := bits.Div64(hi, lo, l.per)
		if tokens < l.burst-b.tokens {
			b.tokens += tokens
			b.credit = credit
			return
		}
	}
	b.tokens = l.burst
	b.credit = 0
}

func (l *Limiter) retry(credit uint64) time.Duration {
	wait := (l.per - credit + l.events - 1) / l.events
	return time.Duration(min(wait, math.MaxInt64))
}

// IPKey groups IPv6 clients by /64 and keys IPv4 clients by their address.
func IPKey(ip netip.Addr) string {
	if ip = ip.Unmap(); ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

// NetKey groups IPv6 clients by /48, the block one site or tunnel customer receives, so the /64s of one
// connection share a budget; IPv4 clients have no wider key.
func NetKey(ip netip.Addr) (string, bool) {
	if ip = ip.Unmap(); ip.Is6() {
		return netip.PrefixFrom(ip, 48).Masked().String(), true
	}
	return "", false
}

// Report writes the rejected decision count for this rule.
func (l *Limiter) Report(counts map[string]uint64) {
	counts[l.name] = l.rejected.Load()
}
