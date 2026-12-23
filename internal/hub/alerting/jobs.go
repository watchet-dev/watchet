package alerting

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

// NotifierLookup looks up the notifier for a hub channel and sends the message.
type NotifierLookup func(ctx context.Context, channelID string, message Message) error

type fallbackState struct {
	mu   sync.Mutex
	last time.Time
}

func (s *fallbackState) allow(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.last.IsZero() && now.Sub(s.last) < time.Hour {
		return false
	}
	s.last = now
	return true
}

// SetNotifierLookup wires direct hub health delivery outside the writer.
func (e *Engine) SetNotifierLookup(lookup NotifierLookup) { e.direct = lookup }

// RegisterJobs adds hub health checks and the job for reminders and messages held back by a mute or a window.
func (e *Engine) RegisterJobs(r *jobs.Runner, snapshot func() health.Snapshot) error {
	if err := r.Register(jobs.Job{Name: "alerting_remind", Schedule: jobs.Every(time.Minute), Timeout: 30 * time.Second, Run: e.remind}); err != nil {
		return err
	}
	return r.Register(jobs.Job{
		Name: "alerting_hub_health", Schedule: jobs.Every(time.Minute), Timeout: 55 * time.Second,
		Run: func(ctx context.Context) error { return e.hubHealth(ctx, snapshot()) },
	})
}

func (e *Engine) remind(ctx context.Context) error {
	return errors.Join(e.remindIncidents(ctx), e.releaseNotices(ctx))
}

func (e *Engine) remindIncidents(ctx context.Context) error {
	return e.db.WriteLow(ctx, func(tx *db.Tx) error {
		// Held messages go first: they count as the incident's last one, so no reminder follows in the same run.
		held, err := heldIncidents(ctx, tx)
		if err != nil {
			return err
		}
		for _, i := range held {
			if err := e.release(ctx, tx, i); err != nil {
				return err
			}
		}
		items, err := reminderCandidates(ctx, tx, tx.Now())
		if err != nil {
			return err
		}
		for _, i := range items {
			k, active, err := e.validate(ctx, tx, &i.Event, false)
			if err != nil {
				return err
			}
			if active {
				if err := e.queue(ctx, tx, scopeID(i.WorkspaceID), i, k, "reminder"); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (e *Engine) hubHealth(ctx context.Context, snapshot health.Snapshot) error {
	failed := make([]string, 0, len(snapshot.Components)+1)
	if !snapshot.DBOK {
		failed = append(failed, "database")
	}
	for name, status := range snapshot.Components {
		if !status.OK {
			failed = append(failed, strings.TrimSuffix(name+": "+status.Detail, ": "))
		}
	}
	slices.Sort(failed)
	event := Event{SourceType: "hub", SourceID: "hub", SourceName: "Hub health", Kind: "hub_health", Severity: Critical, URL: "/admin/system"}
	event.Reason = truncate(strings.Join(failed, "; "), 500)
	err := e.db.Write(ctx, func(tx *db.Tx) error {
		if len(failed) > 0 {
			return e.Open(ctx, tx, event)
		}
		event.Reason = "All components healthy"
		return e.Resolve(ctx, tx, event)
	})
	if err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, ErrInvalidEvent) {
		e.sendHealthDirect(ctx, event)
	}
	return err
}

func (e *Engine) sendHealthDirect(ctx context.Context, event Event) {
	now := e.clock.Now()
	if e.direct == nil || !e.fallback.allow(now) {
		return
	}
	channels, err := enabledChannels(ctx, e.db.Reader(), nil)
	if err != nil {
		e.log.WarnContext(ctx, "could not load hub channels for direct health delivery")
		return
	}
	event.Reason = "Could not record hub health in the database. " + event.Reason
	d, err := e.draft(ctx, e.db.Reader(), nil, incident{Event: event, StartedMS: now.UnixMilli()}, "opened", now)
	if err != nil {
		return
	}
	var attempts sync.WaitGroup
	for _, c := range channels {
		attempts.Go(func() {
			sendCtx, cancel := clock.WithTimeout(ctx, e.clock, 15*time.Second)
			defer cancel()
			if err := e.direct(sendCtx, c.ID, d.message(c)); err != nil {
				e.log.WarnContext(ctx, "direct hub health delivery failed", "channel_id", c.ID)
			}
		})
	}
	attempts.Wait()
}
