package schedule

import (
	"container/heap"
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
	awaitingStart bool
	stopping      bool
	nextStart     time.Time
}

func newRunQueue(s *Scheduler) *runQueue {
	return &runQueue{
		s: s, plans: make(map[Key]*planning), extras: make(map[Key]*planning),
		revs: make(map[Key]int64), keyed: make(map[Key]*task),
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

func (q *runQueue) runNow(key Key, done chan result) {
	if q.stopping {
		done <- result{err: ErrStopped}
		return
	}
	if t := q.keyed[key]; t != nil {
		t.waiters = append(t.waiters, done)
		return
	}
	t := &task{key: key, trigger: CheckNow, waiters: []chan result{done}}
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
		key, asap := p.item.Key, p.asap
		p.asap = false
		if p.oneOff {
			delete(q.extras, key)
		}
		if q.keyed[key] != nil {
			q.planNext(p, now)
			continue
		}
		t := &task{key: key, trigger: p.trigger, plan: p, at: p.at, token: p.token, asap: asap}
		q.keyed[key], q.ready = t, append(q.ready, t)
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

func (q *runQueue) dispatch(now time.Time) {
	if q.stopping || q.awaitingStart || q.running >= q.s.workers || now.Before(q.nextStart) {
		return
	}
	for len(q.ready) > 0 {
		t := q.ready[0]
		q.ready[0] = nil
		q.ready = q.ready[1:]
		if t.queue != nil && t.queue.Err() != nil {
			sendResult(t, result{err: t.queue.Err()})
			continue
		}
		if t.plan != nil && (t.plan.oneOff && (q.plans[t.key] == nil || t.plan.item.Rev != q.revs[t.key]) ||
			!t.plan.oneOff && q.plans[t.key] != t.plan) {
			delete(q.keyed, t.key)
			sendResult(t, result{err: ErrRemoved})
			continue
		}
		q.running++
		q.s.inFlight.Add(1)
		q.awaitingStart = true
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
	q.s.inFlight.Add(-1)
	if t.key != "" {
		delete(q.keyed, t.key)
	}
	sendResult(t, ev.result)
}

func (q *runQueue) nextWake() time.Time {
	if q.stopping {
		return time.Time{}
	}
	var at time.Time
	if len(q.heap) > 0 {
		at = q.heap[0].at
	}
	if len(q.ready) > 0 && !q.awaitingStart && q.running < q.s.workers && (at.IsZero() || q.nextStart.Before(at)) {
		return q.nextStart
	}
	return at
}

func (q *runQueue) beginStop() {
	q.stopping = true
	for _, t := range q.ready {
		if t.key != "" {
			delete(q.keyed, t.key)
		}
		sendResult(t, result{err: ErrStopped})
	}
	q.ready = nil
}

func sendResult(t *task, res result) {
	for _, waiter := range t.waiters {
		waiter <- res
	}
}
