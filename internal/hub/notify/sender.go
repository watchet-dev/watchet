package notify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

// Network supplies online state and registers a callback for recovery.
type Network struct {
	Online   func() bool
	OnOnline func(func())
	// NamesSilent reports that the hub's name servers do not answer (S2-RUN-10).
	NamesSilent func() bool
}

// Sender processes the notification outbox.
type Sender struct {
	db        *db.DB
	keys      *secrets.Keyring
	clock     clock.Clock
	log       *slog.Logger
	network   Network
	notifiers map[string]Notifier
	health    ChannelHealth
	frozen    bool
	wake      chan struct{}
	hubSlots  chan struct{} // sends of hub channels
	slots     chan struct{} // sends of all workspaces together
	cancel    context.CancelFunc
	done      chan struct{}
	inflight  sync.WaitGroup

	mu         sync.Mutex // protects the maps below
	channels   map[string]*channelState
	busy       map[string]bool // channels with a dispatched worker
	workspaces map[string]*workspaceSlots
	unrecorded map[string]*attemptRecord // finished attempts by delivery ID whose result is not written yet
}

type channelState struct {
	gate     chan struct{}
	users    int // protected by Sender.mu
	attempts []sentAttempt
}

// New creates a sender. Register notifiers before starting it.
func New(d *db.DB, keys *secrets.Keyring, c clock.Clock, log *slog.Logger, network Network) *Sender {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Sender{
		db: d, keys: keys, clock: c, log: log, network: network,
		notifiers: make(map[string]Notifier), wake: make(chan struct{}, 1),
		hubSlots: make(chan struct{}, hubParallel), slots: make(chan struct{}, workspacesParallel),
		channels: make(map[string]*channelState), busy: make(map[string]bool),
		workspaces: make(map[string]*workspaceSlots), unrecorded: make(map[string]*attemptRecord),
	}
}

// Register adds a notifier to this sender before Freeze.
func (s *Sender) Register(n Notifier) error {
	if s.frozen {
		return errors.New("notify: notifier registry is frozen")
	}
	if n == nil || n.Kind() == "" {
		return errors.New("notify: notifier kind required")
	}
	kind := n.Kind()
	if _, exists := s.notifiers[kind]; exists {
		return errors.New("notify: duplicate notifier kind")
	}
	s.notifiers[kind] = n
	return nil
}

// Freeze closes the notifier registry.
func (s *Sender) Freeze() { s.frozen = true }

// Start resumes pending alerts and begins processing wakes and ticks.
func (s *Sender) Start(ctx context.Context) error {
	if s.done != nil {
		return errors.New("notify: sender already started")
	}
	if err := s.db.Write(ctx, func(tx *db.Tx) error { return skipInterruptedTests(ctx, tx) }); err != nil {
		return err
	}
	s.Freeze()
	if s.network.OnOnline != nil {
		s.network.OnOnline(s.Wake)
	}
	ctx, s.cancel = context.WithCancel(ctx)
	s.done = make(chan struct{})
	go s.run(ctx)
	return nil
}

// Stop cancels outstanding background deliveries and waits for the sender.
func (s *Sender) Stop(ctx context.Context) error {
	if s.done == nil {
		return nil
	}
	s.cancel()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Wake schedules an outbox pass. It is safe to call after the engine commits.
func (s *Sender) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Sender) online() bool { return s.network.Online == nil || s.network.Online() }

func (s *Sender) run(ctx context.Context) {
	defer close(s.done)
	defer s.inflight.Wait()
	ticker := s.clock.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		s.dispatch(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C():
		}
	}
}

// pass dispatches due deliveries and waits for every worker; tests use it for a deterministic pass.
func (s *Sender) pass(ctx context.Context) {
	s.dispatch(ctx)
	s.inflight.Wait()
}

// dispatch starts one worker per channel that has due rows and no worker yet, and returns at once, so a
// slow channel never holds back a wake for another channel. The send slots bound parallel attempts.
func (s *Sender) dispatch(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	s.recordLate(ctx)
	if !s.online() {
		return
	}
	now := s.clock.Now()
	s.pruneChannels(now)
	s.mu.Lock()
	busy := make([]string, 0, len(s.busy))
	for key := range s.busy {
		busy = append(busy, key)
	}
	finished := make([]string, 0, len(s.unrecorded))
	for id := range s.unrecorded {
		finished = append(finished, id)
	}
	s.mu.Unlock()
	rows, err := due(ctx, s.db.Reader(), now, busy, finished)
	if err != nil {
		s.logError(ctx, err)
		return
	}
	byChannel := make(map[string][]delivery)
	var order []string
	for _, d := range rows {
		key := ""
		if d.channelID != nil {
			key = *d.channelID
		}
		if _, ok := byChannel[key]; !ok {
			order = append(order, key)
		}
		byChannel[key] = append(byChannel[key], d)
	}
	for _, key := range order {
		s.mu.Lock()
		if s.busy[key] {
			s.mu.Unlock()
			continue
		}
		s.busy[key] = true
		s.mu.Unlock()
		batch := byChannel[key]
		s.inflight.Go(func() {
			defer func() {
				s.mu.Lock()
				delete(s.busy, key)
				s.mu.Unlock()
			}()
			s.logError(ctx, s.processChannel(ctx, key, batch))
		})
	}
}

func (s *Sender) logError(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		s.log.ErrorContext(ctx, "notification outbox pass failed", "error", err)
	}
}

func (s *Sender) acquire(ctx context.Context, key string) (*channelState, func(), error) {
	s.mu.Lock()
	state := s.channels[key]
	if state == nil {
		state = &channelState{gate: make(chan struct{}, 1)}
		s.channels[key] = state
	}
	state.users++
	s.mu.Unlock()
	releaseUser := func() {
		s.mu.Lock()
		state.users--
		s.mu.Unlock()
	}
	select {
	case <-ctx.Done():
		releaseUser()
		return nil, nil, ctx.Err()
	case state.gate <- struct{}{}:
		return state, func() {
			<-state.gate
			releaseUser()
		}, nil
	}
}

func (s *Sender) pruneChannels(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, state := range s.channels {
		if state.users == 0 && (len(state.attempts) == 0 || !state.attempts[len(state.attempts)-1].at.Add(rateWindow).After(now)) {
			delete(s.channels, key)
		}
	}
}

func (s *Sender) processChannel(ctx context.Context, key string, rows []delivery) error {
	state, release, err := s.acquire(ctx, key)
	if err != nil {
		return err
	}
	defer release()
	for _, d := range rows {
		if !s.online() || ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := s.process(ctx, state, d, false); err != nil {
			return err
		}
	}
	return nil
}

func (s *Sender) process(ctx context.Context, channel *channelState, d delivery, test bool) (TestResult, error) {
	body, pending, err := readPending(ctx, s.db.Reader(), d, s.clock.Now())
	if err != nil {
		return TestResult{}, err
	}
	if !pending {
		return TestResult{Error: "delivery_unavailable"}, nil
	}
	if d.channelID == nil {
		return s.skip(ctx, d, "channel_unavailable")
	}
	n, cfg, err := s.notifier(ctx, d.workspaceID, *d.channelID)
	if errors.Is(err, errChannelUnavailable) || errors.Is(err, ErrChannelNotFound) {
		return s.skip(ctx, d, "channel_unavailable")
	} else if err != nil {
		return TestResult{}, err
	}
	if !s.online() {
		if test {
			return s.skip(ctx, d, "offline")
		}
		return TestResult{}, nil
	}
	var m Message
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return s.skip(ctx, d, "invalid_message")
	}
	if next := channel.nextAvailable(s.clock.Now(), m.SourceKey()); !next.IsZero() {
		if test {
			return s.skip(ctx, d, "rate_limited")
		}
		if d.event == reportEvent {
			// A report waits for its turn: a summary of missed alerts would lose it. It leaves the due rows until then,
			// or a queue of reports would fill every page of them and hold back the alerts of all other channels.
			return TestResult{}, s.db.Write(ctx, func(tx *db.Tx) error { return delayReports(ctx, tx, d, next) })
		}
		if e, ok := n.(RateExempt); !ok || !e.RateExempt(cfg, m) {
			return TestResult{}, s.collapse(ctx, d, m.SourceKey(), next)
		}
	}
	if m.Fields == nil {
		m.Fields = make(map[string]string, 1)
	}
	m.Fields["delivery_id"] = d.id
	if d.event == reportEvent {
		if m.Report, err = attachment(ctx, s.db.Reader(), d); err != nil {
			return TestResult{}, err
		}
	}
	attempt, err := s.send(ctx, channel, d.workspaceID, m, func(ctx context.Context) (Notifier, json.RawMessage, error) {
		// The row or channel may have changed while waiting for a send slot: send with the current config.
		if _, pending, err := readPending(ctx, s.db.Reader(), d, s.clock.Now()); err != nil {
			return nil, nil, err
		} else if !pending {
			return nil, nil, errNotPending
		}
		n, cfg, err := s.notifier(ctx, d.workspaceID, *d.channelID)
		if errors.Is(err, ErrChannelNotFound) {
			err = errChannelUnavailable
		}
		return n, cfg, err
	})
	if errors.Is(err, errNotPending) {
		return TestResult{Error: "delivery_unavailable"}, nil
	}
	if errors.Is(err, errChannelUnavailable) {
		return s.skip(context.WithoutCancel(ctx), d, "channel_unavailable")
	}
	if errors.Is(err, errOffline) {
		if test {
			return s.skip(context.WithoutCancel(ctx), d, "offline")
		}
		return TestResult{}, nil
	}
	if err != nil {
		if test {
			return s.skip(context.WithoutCancel(ctx), d, "test_interrupted")
		}
		return TestResult{}, err
	}
	if attempt.skip {
		return s.skip(context.WithoutCancel(ctx), d, attempt.error)
	}
	return s.finish(ctx, d, attempt, test)
}

var errChannelUnavailable = errors.New("channel_unavailable")

func (s *Sender) notifier(ctx context.Context, workspaceID *string, id string) (Notifier, json.RawMessage, error) {
	ch, err := readChannel(ctx, s.db.Reader(), workspaceID, id)
	if err != nil {
		return nil, nil, err
	}
	n, supported := s.notifiers[ch.kind]
	if !ch.enabled || !supported {
		return nil, nil, errChannelUnavailable
	}
	cfg, err := s.keys.Open(channelTable, configColumn, id, ch.envelope)
	if err != nil {
		return nil, nil, errChannelUnavailable
	}
	return n, cfg, nil
}

func (s *Sender) skip(ctx context.Context, d delivery, detail string) (TestResult, error) {
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := skipDelivery(ctx, tx, d, detail)
		return err
	})
	return TestResult{Error: detail}, err
}

type attemptResult struct {
	ok        bool
	ref       string // the ID the service gave the sent message (S16-TG-1)
	permanent bool   // a retry cannot succeed, such as a bot the chat has blocked (S9-CH-4)
	uncounted bool   // the hub could not look the receiver up (S1-OUT-11)
	skip      bool   // the notifier sent nothing by the hub's own rule, such as an email limit (S15-LIM-1)
	error     string // of a failed attempt, or a note about a sent message
	delay     time.Duration
	at        time.Time // when the attempt ended
}

var (
	errOffline    = errors.New("offline")
	errNotPending = errors.New("delivery_unavailable")
)

// resolver returns the notifier and the current config of a channel.
type resolver func(context.Context) (Notifier, json.RawMessage, error)

// send runs one attempt once a send slot is free. resolve runs with the slot held, so an edit of the channel made
// while waiting for it is honoured.
func (s *Sender) send(ctx context.Context, state *channelState, workspaceID *string, m Message, resolve resolver) (attemptResult, error) {
	release, err := s.slot(ctx, workspaceID)
	if err != nil {
		return attemptResult{}, err
	}
	defer release()
	return s.attempt(ctx, state, workspaceID, m, resolve)
}

// attempt calls the notifier once. workspaceID is the channel's scope, nil for the hub; the notifier reads it with
// Workspace.
func (s *Sender) attempt(ctx context.Context, state *channelState, workspaceID *string, m Message, resolve resolver) (attemptResult, error) {
	if err := ctx.Err(); err != nil {
		return attemptResult{}, err
	}
	if !s.online() {
		return attemptResult{}, errOffline
	}
	n, cfg, err := resolve(ctx)
	if err != nil {
		return attemptResult{}, err
	}
	clean := configRedactor(cfg)
	state.attempts = append(state.attempts, sentAttempt{at: s.clock.Now(), source: m.SourceKey()})
	timeout, cancel := clock.WithTimeout(withWorkspace(ctx, workspaceID), s.clock, 15*time.Second)
	defer cancel()
	var ref string
	if r, ok := n.(RefSender); ok {
		ref, err = r.SendRef(timeout, cfg, m)
	} else {
		err = n.Send(timeout, cfg, m)
	}
	if err == nil {
		return attemptResult{ok: true, ref: ref, at: s.clock.Now()}, nil
	}
	var note *Note
	if errors.As(err, &note) {
		return attemptResult{ok: true, ref: ref, error: truncate(clean(note.Text), 500), at: s.clock.Now()}, nil
	}
	var skipped interface{ Skipped() bool }
	if errors.As(err, &skipped) && skipped.Skipped() {
		return attemptResult{skip: true, error: err.Error()}, nil
	}
	var retryAfter interface{ RetryAfter() time.Duration }
	var delay time.Duration
	answered := errors.As(err, &retryAfter)
	if answered {
		delay = retryAfter.RetryAfter()
	}
	var permanent interface{ Permanent() bool }
	answered = errors.As(err, &permanent) || answered
	detail := truncate(clean(err.Error()), 500)
	if detail == "" {
		detail = "delivery failed"
	}
	return attemptResult{
		error: detail, delay: delay, permanent: permanent != nil && permanent.Permanent(), at: s.clock.Now(),
		uncounted: !answered && s.network.NamesSilent != nil && s.network.NamesSilent(),
	}, nil
}

var retryDelays = [...]time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}

// namesRetry is the pause after an attempt that does not count.
const namesRetry = time.Minute

func (s *Sender) finish(ctx context.Context, d delivery, attempt attemptResult, test bool) (TestResult, error) {
	retry := !attempt.ok && !attempt.permanent && !test && (attempt.uncounted || d.attempts < len(retryDelays))
	delay := attempt.delay
	switch {
	case retry && attempt.uncounted:
		delay = namesRetry
	case retry:
		delay = max(delay, retryDelays[d.attempts])
	}
	if test {
		// Once attempted, a test must be terminal even if the HTTP client disconnects.
		ctx = context.WithoutCancel(ctx)
	}
	r := &attemptRecord{delivery: d, attempt: attempt, retry: retry, delay: delay}
	applied, err := s.record(ctx, r)
	if err != nil {
		s.remember(r)
	} else if !applied {
		return TestResult{Error: "delivery_unavailable"}, nil
	}
	return TestResult{OK: attempt.ok, Error: attempt.error}, err
}
