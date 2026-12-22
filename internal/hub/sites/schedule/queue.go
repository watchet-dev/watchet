package schedule

import (
	"container/heap"
	"slices"
	"time"
)

type planning struct {
	item    Item
	at      time.Time
	index   int
	oneOff  bool
	asap    bool
	trigger Trigger
	token   any
}

type planHeap []*planning

func (h planHeap) Len() int { return len(h) }
func (h planHeap) Less(i, j int) bool {
	if h[i].at.Equal(h[j].at) {
		return h[i].item.Key < h[j].item.Key
	}
	return h[i].at.Before(h[j].at)
}

func (h planHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = i, j
}

func (h *planHeap) Push(value any) {
	p := value.(*planning)
	p.index = len(*h)
	*h = append(*h, p)
}

func (h *planHeap) Pop() any {
	old := *h
	last := len(old) - 1
	p := old[last]
	old[last], p.index = nil, -1
	*h = old[:last]
	return p
}

type runQueue struct {
	s             *Scheduler
	plans, extras map[Key]*planning
	revs          map[Key]int64
	keyed         map[Key]*task
	heap          planHeap
	ready         []*task
	running       int
	owned         map[string]int // running tasks per owner
	awaitingStart bool
	stopping      bool
	nextStart     time.Time
}

func newRunQueue(s *Scheduler) *runQueue {
	return &runQueue{
		s: s, plans: make(map[Key]*planning), extras: make(map[Key]*planning),
		revs: make(map[Key]int64), keyed: make(map[Key]*task), owned: make(map[string]int),
	}
}

func (q *runQueue) upsert(it Item) {
	if q.stopping || it.Interval <= 0 || it.Rev < q.revs[it.Key] {
		return
	}
	q.remove(it.Key, it.Rev)
	now := q.s.clock.Now()
	at := it.First
	switch {
	case it.Immediate:
		at = now
	case !at.After(now):
		at = now.Add(time.Duration(q.s.rnd(int64(min(it.Interval, 30*time.Second)))))
	}
	p := &planning{item: it, at: at, asap: it.Immediate}
	q.plans[it.Key] = p
	heap.Push(&q.heap, p)
}

func (q *runQueue) remove(key Key, rev int64) {
	if rev < q.revs[key] {
		return
	}
	q.revs[key] = rev
	for _, p := range []*planning{q.plans[key], q.extras[key]} {
		if p != nil && p.index >= 0 {
			heap.Remove(&q.heap, p.index)
		}
	}
	delete(q.plans, key)
	delete(q.extras, key)
}

func (q *runQueue) after(key Key, delay time.Duration, trigger Trigger, token any) {
	if q.stopping || q.plans[key] == nil {
		return
	}
	if old := q.extras[key]; old != nil {
		heap.Remove(&q.heap, old.index)
	}
	p := &planning{item: q.plans[key].item, at: q.s.clock.Now().Add(delay), oneOff: true, trigger: trigger, token: token}
	q.extras[key] = p
	heap.Push(&q.heap, p)
}

func (q *runQueue) runNow(owner string, key Key, done chan result) {
	if q.stopping {
		done <- result{err: ErrStopped}
		return
	}
	if t := q.keyed[key]; t != nil {
		if q.stale(t) {
			t.late = append(t.late, done)
		} else {
			t.waiters = append(t.waiters, done)
		}
		return
	}
	t := &task{key: key, owner: owner, trigger: CheckNow, waiters: []chan result{done}}
	q.keyed[key], q.ready = t, append(q.ready, t)
}

func (q *runQueue) enqueueDraft(t *task) {
	if q.stopping {
		sendResult(t, result{err: ErrStopped})
		return
	}
	q.ready = append(q.ready, t)
}

func (q *runQueue) promote(now time.Time) {
	if q.stopping {
		return
	}
	for len(q.heap) > 0 && !q.heap[0].at.After(now) {
		p := heap.Pop(&q.heap).(*planning)
		if p.oneOff {
			delete(q.extras, p.item.Key)
		}
		switch t := q.keyed[p.item.Key]; {
		case t == nil:
			q.enqueue(p)
		case !p.oneOff && q.stale(t):
			t.next = p
		default:
			p.asap = false
			q.planNext(p, now)
		}
	}
}

func (q *runQueue) enqueue(p *planning) {
	t := &task{key: p.item.Key, owner: p.item.Owner, trigger: p.trigger, plan: p, at: p.at, token: p.token, asap: p.asap}
	p.asap = false
	q.keyed[t.key], q.ready = t, append(q.ready, t)
}

// dropped reports whether the plan behind a queued task was replaced or removed.
func (q *runQueue) dropped(t *task) bool {
	if t.plan == nil {
		return false
	}
	if t.plan.oneOff {
		return q.plans[t.key] == nil || t.plan.item.Rev != q.revs[t.key]
	}
	return q.plans[t.key] != t.plan
}

// stale reports whether the task cannot answer for the key's current revision: it runs an older one, or it is
// queued and will be dropped.
func (q *runQueue) stale(t *task) bool {
	if t.started {
		return t.rev < q.revs[t.key]
	}
	return q.dropped(t)
}

// release frees the key of a task that ended or was dropped and queues what waited for it (S2-SCH-9).
func (q *runQueue) release(t *task) {
	if t.key == "" {
		return
	}
	delete(q.keyed, t.key)
	if t.next != nil && q.plans[t.key] == t.next && !q.stopping {
		q.enqueue(t.next)
	}
	for _, done := range t.late {
		q.runNow(t.owner, t.key, done)
	}
}

func (q *runQueue) planNext(p *planning, now time.Time) {
	if p == nil || p.oneOff || q.plans[p.item.Key] != p || q.stopping {
		return
	}
	interval := p.item.Interval
	width := int64(interval / 20)
	p.at = p.at.Add(interval + time.Duration(q.s.rnd(2*width+1)-width))
	if p.at.Before(now.Add(-interval)) {
		p.at = now
	}
	heap.Push(&q.heap, p)
}

// share is how many workers one owner may use: all of them while the plans have one owner, else half (S2-SCH-10).
func (q *runQueue) share() int {
	var owner string
	for _, p := range q.plans {
		if owner == "" {
			owner = p.item.Owner
		}
		if p.item.Owner != owner {
			return (q.s.workers + 1) / 2
		}
	}
	return q.s.workers
}

// startable returns the index of the first queued task whose owner has a free share, or -1.
func (q *runQueue) startable() int {
	if len(q.ready) == 0 || q.stopping || q.awaitingStart || q.running >= q.s.workers {
		return -1
	}
	share := q.share()
	return slices.IndexFunc(q.ready, func(t *task) bool { return q.owned[t.owner] < share })
}

func (q *runQueue) dispatch(now time.Time) {
	if now.Before(q.nextStart) {
		return
	}
	for i := q.startable(); i >= 0; i = q.startable() {
		t := q.ready[i]
		q.ready = slices.Delete(q.ready, i, i+1)
		if t.queue != nil && t.queue.Err() != nil {
			sendResult(t, result{err: t.queue.Err()})
			continue
		}
		if q.dropped(t) {
			sendResult(t, result{err: ErrRemoved})
			q.release(t)
			continue
		}
		q.running++
		q.owned[t.owner]++
		q.s.inFlight.Add(1)
		q.awaitingStart = true
		t.started, t.rev = true, q.revs[t.key]
		if t.begin != nil {
			close(t.begin)
		}
		q.s.jobs <- t
		return
	}
}

func (q *runQueue) observe(ev event) {
	t := ev.task
	if ev.accepted != nil {
		q.awaitingStart = false
		q.nextStart = ev.started.Add(startSpacing)
		if t.trigger == Scheduled && t.plan != nil {
			q.planNext(t.plan, ev.started)
		}
		close(ev.accepted)
		return
	}
	q.running--
	if q.owned[t.owner]--; q.owned[t.owner] == 0 {
		delete(q.owned, t.owner)
	}
	q.s.inFlight.Add(-1)
	sendResult(t, ev.result)
	q.release(t)
}

func (q *runQueue) nextWake() time.Time {
	if q.stopping {
		return time.Time{}
	}
	var at time.Time
	if len(q.heap) > 0 {
		at = q.heap[0].at
	}
	if (at.IsZero() || q.nextStart.Before(at)) && q.startable() >= 0 {
		return q.nextStart
	}
	return at
}

func (q *runQueue) beginStop() {
	q.stopping = true
	ready := q.ready
	q.ready = nil
	for _, t := range ready {
		sendResult(t, result{err: ErrStopped})
		q.release(t)
	}
}

func sendResult(t *task, res result) {
	for _, waiter := range t.waiters {
		waiter <- res
	}
}
