package cmd

import (
	"log/slog"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

type commandQueue struct {
	active  bool
	waiting []*queuedCommand
}

type queuedCommand struct {
	entry        *entry
	ready        chan struct{}
	lastProgress time.Time
}

// Queue operations hold Runner.mu. A waiting entry is active for deduplication
// but takes a running slot only when its queue is free.
func (r *Runner) enqueue(e *entry, spec Spec) {
	queue := r.queues[spec.Queue]
	if queue == nil {
		queue = &commandQueue{}
		r.queues[spec.Queue] = queue
	}
	item := &queuedCommand{entry: e, ready: make(chan struct{})}
	queue.waiting = append(queue.waiting, item)
	r.running[e.ID] = true
	r.ack(e)
	r.startQueued()
	select {
	case <-item.ready:
	default:
		r.queueProgress(queue, item)
		ticker := r.clock.NewTicker(time.Minute)
		go r.reportQueuePosition(queue, item, ticker)
	}
}

func (r *Runner) startQueued() {
	if r.ctx.Err() != nil {
		return
	}
	for _, queue := range r.queues {
		if queue.active || len(queue.waiting) == 0 {
			continue
		}
		select {
		case r.slots <- struct{}{}:
		default:
			return
		}
		item := queue.waiting[0]
		queue.waiting[0] = nil
		queue.waiting = queue.waiting[1:]
		queue.active = true
		close(item.ready)
		spec := r.registry.specs[item.entry.Name]
		r.launch(r.ctx, item.entry, spec, item.lastProgress)
	}
}

func (r *Runner) reportQueuePosition(queue *commandQueue, item *queuedCommand, ticker clock.Ticker) {
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-item.ready:
			return
		case <-ticker.C():
			r.mu.Lock()
			r.queueProgress(queue, item)
			r.mu.Unlock()
		}
	}
}

func (r *Runner) queueProgress(queue *commandQueue, item *queuedCommand) {
	for i, waiting := range queue.waiting {
		if waiting != item {
			continue
		}
		data := struct {
			State    string `json:"state"`
			Position int    `json:"position"`
		}{State: "queued", Position: i + 1}
		if err := r.live("command_progress", item.entry.ID, data); err != nil {
			slog.Debug("queued command progress dropped", "error", err)
		}
		item.lastProgress = r.clock.Now()
		return
	}
}
