package alerting

import (
	"cmp"
	"context"
	"errors"
	"maps"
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

func (s *fallbackState) due(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last.IsZero() || now.Sub(s.last) >= time.Hour
}

func (s *fallbackState) sent(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = now
}

const (
	hubHealth = "hub_health"
	jobPrefix = "job:" // starts the detail of an incident about one job of the hub
	// healthWriteWait bounds in real time how long the hub health job waits for the database writer.
	healthWriteWait = 20 * time.Second
)

var errWriterStuck = errors.New("the database writer does not answer")

// SetNotifierLookup wires direct hub health delivery outside the writer.
func (e *Engine) SetNotifierLookup(lookup NotifierLookup) { e.direct = lookup }

// RegisterJobs adds hub health checks and the job for reminders and messages held back by a mute or a window.
func (e *Engine) RegisterJobs(r *jobs.Runner, snapshot func() health.Snapshot) error {
	if err := r.Register(jobs.Job{Name: "alerting_remind", Schedule: jobs.Every(time.Minute), Timeout: 30 * time.Second, Run: e.remind}); err != nil {
		return err
	}
	e.lateJobs = r.Late
	return r.Register(jobs.Job{
		Name: "alerting_hub_health", Schedule: jobs.Every(time.Minute), Timeout: 55 * time.Second,
		Run: func(ctx context.Context) error { return e.hubHealth(ctx, snapshot()) },
	})
}

func (e *Engine) remind(ctx context.Context) error {
	return errors.Join(e.remindIncidents(ctx), e.releaseNotices(ctx))
}

// remindIncidents gives every incident a transaction of its own, so one that fails does not silence the others. Held
// messages go first: they count as the incident's last one, so no reminder follows in the same run.
func (e *Engine) remindIncidents(ctx context.Context) error {
	held, err := heldIncidents(ctx, e.db.Reader())
	if err != nil {
		return err
	}
	released := jobs.Each(ctx, held, incident.label, func(ctx context.Context, i incident) error {
		return e.db.WriteLow(ctx, func(tx *db.Tx) error {
			again, err := heldIncident(ctx, tx, i.ID)
			if err != nil || len(again) == 0 {
				return err
			}
			return e.release(ctx, tx, again[0])
		})
	})
	items, err := reminderCandidates(ctx, e.db.Reader(), e.clock.Now())
	if err != nil {
		return errors.Join(released, err)
	}
	return errors.Join(released, jobs.Each(ctx, items, incident.label, func(ctx context.Context, i incident) error {
		return e.db.WriteLow(ctx, func(tx *db.Tx) error { return e.repeat(ctx, tx, i.ID) })
	}))
}

func (e *Engine) repeat(ctx context.Context, tx *db.Tx, id string) error {
	again, err := reminderCandidate(ctx, tx, tx.Now(), id)
	if err != nil || len(again) == 0 {
		return err
	}
	i := again[0]
	k, active, err := e.validate(ctx, tx, &i.Event, false)
	if err != nil || !active {
		return err
	}
	return e.queue(ctx, tx, scopeID(i.WorkspaceID), i, k, "reminder")
}

func (i incident) label() string { return "incident " + i.ID }

// hubHealth keeps one incident per failing component and per late job of the hub (S1-ENG-17, S1-ENG-21).
func (e *Engine) hubHealth(ctx context.Context, snapshot health.Snapshot) error {
	failed := make(map[string]string, len(snapshot.Components)+1)
	if !snapshot.DBOK {
		e.databaseFailed = e.clock.Now()
		failed["database"] = "the database does not take writes"
	}
	undecided := e.addLateJobs(failed)
	for name, status := range snapshot.Components {
		if !status.OK {
			failed[name] = cmp.Or(status.Detail, "not healthy")
		}
	}
	err := e.writeBounded(ctx, func(ctx context.Context, tx *db.Tx) error { return e.recordHealth(ctx, tx, failed, undecided) })
	if err == nil || ctx.Err() != nil || errors.Is(err, ErrInvalidEvent) {
		return err
	}
	e.databaseFailed = e.clock.Now()
	if errors.Is(err, errWriterStuck) && snapshot.DBOK {
		// One long transaction is not a failure yet: the health probe has to see it several times.
		return err
	}
	lines := make([]string, 0, len(failed))
	for _, name := range slices.Sorted(maps.Keys(failed)) {
		lines = append(lines, name+": "+failed[name])
	}
	event := healthEvent("", truncate(strings.Join(lines, "; "), 500))
	e.sendHealthDirect(ctx, event)
	return err
}

// addLateJobs adds the late jobs to the failures and returns those that may become late: their incidents stay as they
// are. Failures count from the moment the database last failed: while it does, most jobs fail too.
func (e *Engine) addLateJobs(failed map[string]string) (undecided []string) {
	if e.lateJobs == nil {
		return nil
	}
	late, names := e.lateJobs(e.databaseFailed)
	for _, job := range late {
		reason := "a run of the job does not end"
		if job.Err != "" {
			// One line, and short: several failures share the message sent past the database.
			reason = "every run of the job fails: " + truncate(strings.ReplaceAll(job.Err, "\n", ", "), 200)
		}
		failed[jobPrefix+job.Name] = reason
	}
	for _, name := range names {
		undecided = append(undecided, jobPrefix+name)
	}
	return undecided
}

func healthEvent(component, reason string) Event {
	return Event{
		SourceType: "hub", SourceID: "hub", DetailID: component, SourceName: "Hub health", Kind: hubHealth,
		Severity: Critical, Reason: reason, URL: "/admin/system",
	}
}

func (e *Engine) recordHealth(ctx context.Context, tx *db.Tx, failed map[string]string, undecided []string) error {
	open, err := OpenDetails(ctx, tx, "", "hub", "hub")
	if err != nil {
		return err
	}
	for _, i := range open {
		if _, failing := failed[i.DetailID]; i.Kind != hubHealth || failing || slices.Contains(undecided, i.DetailID) {
			continue
		}
		event := healthEvent(i.DetailID, "component healthy")
		if i.DetailID != "" || len(failed) == 0 {
			err = e.Resolve(ctx, tx, event)
		} else {
			// One incident for the whole hub, as earlier versions kept it, gives way to those of its components.
			err = e.closeSilently(ctx, tx, event)
		}
		if err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(failed)) {
		if err := e.Open(ctx, tx, healthEvent(name, truncate(failed[name], 500))); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) closeSilently(ctx context.Context, tx *db.Tx, event Event) error {
	i, err := openIncident(ctx, tx, nil, dedupeKey(event))
	if err != nil || i.ID == "" {
		return err
	}
	i.Reason = event.Reason
	return e.resolve(ctx, tx, nil, i, true)
}

// writeBounded runs a write that must not wait for a stuck writer. A write left behind ends with its context, and the
// next one is not started before that.
func (e *Engine) writeBounded(ctx context.Context, fn func(context.Context, *db.Tx) error) error {
	if !e.healthWriting.CompareAndSwap(false, true) {
		return errWriterStuck
	}
	writeCtx, cancel := clock.WithTimeout(ctx, clock.Real(), e.healthWait)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		err := e.db.Write(writeCtx, func(tx *db.Tx) error { return fn(writeCtx, tx) })
		e.healthWriting.Store(false)
		done <- err
	}()
	select {
	case err := <-done:
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return errWriterStuck
		}
		return err
	case <-writeCtx.Done():
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errWriterStuck
	}
}

// sendHealthDirect tells the hub channels without the database, once an hour. The hour starts when a channel accepted
// the message; until then every run tries again.
func (e *Engine) sendHealthDirect(ctx context.Context, event Event) {
	now := e.clock.Now()
	if e.direct == nil || !e.fallback.due(now) {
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
				return
			}
			e.fallback.sent(now)
		})
	}
	attempts.Wait()
}
