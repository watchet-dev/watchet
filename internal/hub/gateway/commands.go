package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

const AgentInfo = "agent.info"

const (
	maxCommandData = 64 << 10
	defaultTimeout = 30
	maxError       = 500
)

var (
	ErrAgentOffline   = errors.New("agent offline")
	ErrInvalidCommand = errors.New("invalid agent command")
	commandName       = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}\.[a-z][a-z0-9_]{0,31}$`)
)

type SendOpts struct {
	TimeoutS  int
	Redeliver bool
	Until     time.Time
	// Check runs inside the command insertion transaction before any delivery.
	Check func(context.Context, *db.Tx) error
}

type CommandResult struct {
	ID, Name, State string
	Result          json.RawMessage
	Error           string
}

type ProgressEvent struct {
	ID, ServerID, Name string
	Data               json.RawMessage
	At                 time.Time
}

type Dispatcher interface {
	Send(context.Context, string, string, any, SendOpts) (string, error)
	Call(context.Context, string, string, any, SendOpts) (CommandResult, error)
	OnResult(string, func(context.Context, *db.Tx, Peer, CommandResult) error) error
	OnProgress(string, func(ProgressEvent)) error
}

var _ Dispatcher = (*Gateway)(nil)

func (g *Gateway) OnResult(name string, h func(context.Context, *db.Tx, Peer, CommandResult) error) error {
	if g.frozen || !validCommand(name) || h == nil || g.results[name] != nil {
		return errRegistryEntry
	}
	g.results[name] = h
	return nil
}

// OnLateResult lets a module reconcile its own state from a result arriving after command finality.
func (g *Gateway) OnLateResult(name string, h func(context.Context, *db.Tx, Peer, CommandResult) error) error {
	if g.frozen || !validCommand(name) || h == nil || g.lateResults[name] != nil {
		return errRegistryEntry
	}
	g.lateResults[name] = h
	return nil
}

func (g *Gateway) OnSent(name string, h func(context.Context, *db.Tx, Peer, string) error) error {
	if g.frozen || !validCommand(name) || h == nil || g.sent[name] != nil {
		return errRegistryEntry
	}
	g.sent[name] = h
	return nil
}

func (g *Gateway) OnProgress(name string, h func(ProgressEvent)) error {
	if g.frozen || !validCommand(name) || h == nil {
		return errRegistryEntry
	}
	g.progress[name] = append(g.progress[name], h)
	return nil
}

func validCommand(name string) bool { return commandName.MatchString(name) }

func (g *Gateway) Send(ctx context.Context, serverID, name string, args any, opt SendOpts) (string, error) {
	c, err := g.newCommand(name, args, opt)
	if err != nil {
		return "", err
	}
	return g.submitCommand(ctx, serverID, c, opt.Check)
}

// SendTx inserts a command with the caller's transaction and delivers it after commit.
func (g *Gateway) SendTx(ctx context.Context, tx *db.Tx, serverID, name string, args any, opt SendOpts) (string, error) {
	c, err := g.newCommand(name, args, opt)
	if err != nil {
		return "", err
	}
	initial := g.liveSession(serverID)
	if initial == nil && !c.Redeliver {
		return "", ErrAgentOffline
	}
	if err := insertForServer(ctx, tx, serverID, c, opt.Check); err != nil {
		return "", err
	}
	tx.AfterCommitContext(func(ctx context.Context) {
		delivery, cancel := clock.WithTimeout(context.WithoutCancel(ctx), clock.Real(), 5*time.Second)
		defer cancel()
		if err := g.sendCommitted(delivery, serverID, c, initial); err != nil {
			g.log.WarnContext(delivery, "agent command delivery failed", "command_id", c.ID, "error", err)
		}
	})
	return c.ID, nil
}

func (g *Gateway) Call(ctx context.Context, serverID, name string, args any, opt SendOpts) (CommandResult, error) {
	c, err := g.newCommand(name, args, opt)
	if err != nil {
		return CommandResult{}, err
	}
	wake := make(chan CommandResult, 1)
	g.mu.Lock()
	g.waiters[c.ID] = wake
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		delete(g.waiters, c.ID)
		g.mu.Unlock()
	}()
	id, err := g.submitCommand(ctx, serverID, c, opt.Check)
	if err != nil {
		return CommandResult{}, err
	}
	select {
	case result := <-wake:
		return result, nil
	case <-ctx.Done():
		return CommandResult{ID: id, Name: name}, ctx.Err()
	}
}

func (g *Gateway) newCommand(name string, args any, opt SendOpts) (commandRow, error) {
	if !validCommand(name) {
		return commandRow{}, fmt.Errorf("%w: name", ErrInvalidCommand)
	}
	if opt.TimeoutS == 0 {
		opt.TimeoutS = defaultTimeout
	}
	if opt.TimeoutS < 1 || opt.TimeoutS > 86400 {
		return commandRow{}, fmt.Errorf("%w: timeout", ErrInvalidCommand)
	}
	var until *int64
	if !opt.Until.IsZero() {
		if !opt.Redeliver || !opt.Until.After(g.clock.Now()) {
			return commandRow{}, fmt.Errorf("%w: redelivery expiry", ErrInvalidCommand)
		}
		stamp := opt.Until.UnixMilli()
		until = &stamp
	}
	if name == "agent.update" && (!opt.Redeliver || opt.Until.IsZero()) {
		return commandRow{}, ErrInvalidCommand
	}
	raw, err := commandArgs(args)
	if err != nil {
		return commandRow{}, err
	}
	return commandRow{ID: db.NewID(g.clock), Name: name, Args: raw, TimeoutS: opt.TimeoutS, Redeliver: opt.Redeliver, UntilMS: until}, nil
}

func commandArgs(args any) (json.RawMessage, error) {
	raw, err := json.Marshal(args)
	if err != nil || len(raw) > maxCommandData || !proto.IsObject(raw) {
		return nil, fmt.Errorf("%w: arguments", ErrInvalidCommand)
	}
	return raw, nil
}

// ReplaceArgsTx gives a command that still waits for its first delivery new arguments. It changes nothing once the
// command was sent.
func (g *Gateway) ReplaceArgsTx(ctx context.Context, tx *db.Tx, workspace, server, id string, args any) error {
	raw, err := commandArgs(args)
	if err != nil {
		return err
	}
	return replaceArgs(ctx, tx, Peer{WorkspaceID: workspace, ServerID: server}, id, raw)
}

func (g *Gateway) submitCommand(ctx context.Context, serverID string, c commandRow, check func(context.Context, *db.Tx) error) (string, error) {
	s := g.liveSession(serverID)
	if s == nil && !c.Redeliver {
		return "", ErrAgentOffline
	}
	if err := g.enqueueCommand(ctx, serverID, c, check); err != nil {
		return "", err
	}
	return c.ID, g.sendCommitted(ctx, serverID, c, s)
}

func (g *Gateway) sendCommitted(ctx context.Context, serverID string, c commandRow, initial *session) error {
	// Check again after commit so a reconnect concurrent with the insert sees it.
	current := g.liveSession(serverID)
	sendErr := ErrAgentOffline
	if current != nil {
		sendErr = current.deliver(ctx, c, false)
		if !errors.Is(sendErr, ErrAgentOffline) || c.Redeliver {
			return sendErr
		}
	}
	if c.Redeliver {
		return nil
	}
	// The connection was lost before delivery began.
	tail, cancel := clock.WithTimeout(context.WithoutCancel(ctx), clock.Real(), time.Second)
	defer cancel()
	err := g.finishHubCommand(tail, finalRetry{
		final: commandFailure(initial.peer, c, "agent offline"), previousState: "pending",
	})
	return errors.Join(sendErr, err)
}

func (g *Gateway) enqueueCommand(ctx context.Context, serverID string, c commandRow, check func(context.Context, *db.Tx) error) error {
	return g.db.Write(ctx, func(tx *db.Tx) error {
		return insertForServer(ctx, tx, serverID, c, check)
	})
}

func insertForServer(ctx context.Context, tx *db.Tx, serverID string, c commandRow, check func(context.Context, *db.Tx) error) error {
	if check != nil {
		if err := check(transactionContext(ctx, tx), tx); err != nil {
			return err
		}
	}
	workspace, err := servers.Scope(ctx, tx, serverID)
	if err != nil {
		return err
	}
	return insertCommand(ctx, tx, Peer{ServerID: serverID, WorkspaceID: workspace}, c)
}

func (s *session) deliver(ctx context.Context, c commandRow, redelivery bool) error {
	var sent bool
	var stamp int64
	// Not a low-priority write: the row was inserted with a normal one, and it would wait out a low disk unsent.
	err := s.Write(ctx, func(tx *db.Tx) error {
		var err error
		stamp = tx.Now().UnixMilli()
		sent, err = markSent(ctx, tx, s.peer, s.id, c.ID, stamp, redelivery)
		if sent && err == nil {
			// The arguments may have changed since c was read (ReplaceArgsTx).
			row, err := getCommand(ctx, tx, s.peer, c.ID)
			if err != nil {
				return err
			}
			c.Args = row.Args
			if hook := s.g.sent[c.Name]; hook != nil {
				return hook(transactionContext(ctx, tx), tx, s.peer, c.ID)
			}
		}
		if err != nil || sent || redelivery {
			return err
		}
		row, err := getCommand(ctx, tx, s.peer, c.ID)
		if err == nil && row.State == "pending" && (row.UntilMS == nil || *row.UntilMS > stamp) {
			return ErrAgentOffline
		}
		return err
	})
	if err != nil {
		if errors.Is(err, ErrRevoked) || errors.Is(err, db.ErrNotFound) {
			return errors.Join(ErrAgentOffline, err)
		}
		if !errors.Is(err, ErrAgentOffline) {
			s.deliverLater(c)
		}
		return err
	}
	if !sent {
		return nil
	}
	data, err := json.Marshal(proto.Command{Name: c.Name, Args: c.Args, TimeoutS: c.TimeoutS})
	if err != nil {
		return err
	}
	m := s.g.frame(s.version, "command", nil, data)
	m.ID = c.ID
	if err := s.sendLive(ctx, m); err == nil {
		return nil
	}
	defer s.deliverLater(c) // the connection can outlive a send that ran out of time
	repair, cancel := clock.WithTimeout(context.WithoutCancel(ctx), clock.Real(), time.Second)
	defer cancel()
	if c.Redeliver {
		err = s.g.db.WriteLow(repair, func(tx *db.Tx) error {
			return failDelivery(repair, tx, s.peer, s.id, c, stamp)
		})
	} else {
		err = s.g.finishHubCommand(repair, finalRetry{
			final: commandFailure(s.peer, c, "agent offline"), previousState: "sent", sentMS: stamp,
		})
	}
	return errors.Join(ErrAgentOffline, err)
}

const (
	firstRedelivery = 5 * time.Second
	maxRedelivery   = time.Minute
)

// deliverLater wakes deliverPending for a command that did not go out.
func (s *session) deliverLater(c commandRow) {
	if !c.Redeliver {
		return
	}
	select {
	case s.undelivered <- struct{}{}:
	default:
	}
}

// deliverPending sends what waited for this connect, then lives as long as the session: a command the hub failed to
// mark as sent (a busy database, a sent hook) goes out a few seconds later, not at the next connect, which can be
// weeks away (S1-CMD-6).
func (s *session) deliverPending(ctx context.Context) {
	var earlier map[string]bool
	earlier, failed := s.redeliver(ctx, earlier)
	delay := firstRedelivery
	for {
		if !failed {
			delay = firstRedelivery
			select {
			case <-ctx.Done():
				return
			case <-s.undelivered:
			}
		}
		if s.g.clock.Sleep(ctx, delay) != nil {
			return
		}
		delay = min(2*delay, maxRedelivery)
		select {
		case <-s.undelivered: // this round covers it
		default:
		}
		earlier, failed = s.redeliver(ctx, earlier)
	}
}

// redeliver sends the waiting commands, oldest first, and reports whether one is left that this session should try
// again. earlier holds the commands sent on an earlier connection that this one still has to repeat, nil until the first
// round has read them: what this connection sent itself is never sent on it twice.
func (s *session) redeliver(ctx context.Context, earlier map[string]bool) (left map[string]bool, failed bool) {
	commands, err := deliverableCommands(ctx, s.g.db.Reader(), s.peer, s.g.clock.Now().UnixMilli())
	if err != nil {
		if ctx.Err() == nil {
			s.g.log.WarnContext(ctx, "could not load pending agent commands", "server_id", s.peer.ServerID, "error", err)
		}
		return earlier, true
	}
	first := earlier == nil
	if first {
		earlier = make(map[string]bool)
		for _, c := range commands {
			if c.State == "sent" {
				earlier[c.ID] = true
			}
		}
	}
	for _, c := range commands {
		if !first && (!c.Redeliver || c.State == "sent" && !earlier[c.ID]) {
			continue
		}
		err := s.deliver(ctx, c, c.State == "sent")
		if err == nil {
			delete(earlier, c.ID)
			continue
		}
		if ctx.Err() != nil || errors.Is(err, ErrAgentOffline) {
			return earlier, false
		}
		// One command that failed (a write, a sent hook) stays pending for the next try; the rest still go (S1-CMD-6).
		s.g.log.WarnContext(ctx, "could not deliver agent command", "server_id", s.peer.ServerID, "command_id", c.ID, "error", err)
		failed = true
	}
	return earlier, failed
}

func (s *session) commandAck(ctx context.Context, id string) error {
	return s.Write(ctx, func(tx *db.Tx) error {
		c, err := s.lookupCommand(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.State != "pending" && c.State != "sent" {
			return nil
		}
		return ackCommand(ctx, tx, s.peer, id, tx.Now().UnixMilli())
	})
}

func (s *session) commandProgress(ctx context.Context, m proto.Envelope) error {
	var event ProgressEvent
	err := s.Write(ctx, func(tx *db.Tx) error {
		c, err := s.lookupCommand(ctx, tx, *m.Re)
		if err != nil {
			return err
		}
		event = ProgressEvent{ID: c.ID, ServerID: s.peer.ServerID, Name: c.Name, Data: m.Data, At: tx.Now()}
		if c.Name == "agent.update" && (c.State == "sent" || c.State == "acked") {
			var phase struct {
				Phase string `json:"phase"`
			}
			if json.Unmarshal(m.Data, &phase) == nil && (phase.Phase == "downloading" || phase.Phase == "verifying" || phase.Phase == "restarting") {
				return recordUpdatePhase(ctx, tx, c.ID, phase.Phase, event.At.UnixMilli())
			}
		}
		return recordProgress(ctx, tx, s.peer, c.ID, event.At.UnixMilli())
	})
	if err != nil {
		return err
	}
	for _, h := range s.g.progress[event.Name] {
		h(event)
	}
	return nil
}

func (s *session) commandResult(ctx context.Context, m proto.Envelope) error {
	var wire struct {
		proto.CommandResult
		OK *bool `json:"ok"`
	}
	if json.Unmarshal(m.Data, &wire) != nil || wire.OK == nil || !validCommand(wire.Name) ||
		*wire.OK && (!proto.IsObject(wire.Result) || wire.Error != nil) ||
		!*wire.OK && (wire.Error == nil || wire.Error.Code == "") {
		return ErrBadMessage
	}
	body := wire.CommandResult
	body.OK = *wire.OK
	var result CommandResult
	err := s.Write(ctx, func(tx *db.Tx) error {
		c, err := s.lookupCommand(ctx, tx, *m.Re)
		if err != nil {
			return err
		}
		if c.Name != body.Name {
			return ErrBadMessage
		}
		if c.State == "done" || c.State == "failed" {
			if handler := s.g.lateResults[c.Name]; handler != nil {
				return handler(transactionContext(ctx, tx), tx, s.peer, makeResult(c, body))
			}
			return nil
		}
		result = makeResult(c, body)
		if err := finishCommand(ctx, tx, s.peer, result); err != nil {
			return err
		}
		return s.g.runResultHandler(ctx, tx, hubResult{result: result, peer: s.peer})
	})
	if err != nil {
		return err
	}
	err = s.sendAck(ctx, m.ID)
	if result.ID != "" {
		s.g.wake(result)
	}
	return err
}

func (s *session) lookupCommand(ctx context.Context, tx *db.Tx, id string) (commandRow, error) {
	c, err := getCommand(ctx, tx, s.peer, id)
	if errors.Is(err, db.ErrNotFound) {
		return c, ErrBadMessage
	}
	return c, err
}

func makeResult(c commandRow, body proto.CommandResult) CommandResult {
	res := CommandResult{ID: c.ID, Name: c.Name, State: "done"}
	if !body.OK {
		res.State = "failed"
		res.Error = truncateError(redact.String(body.Error.Code + ": " + body.Error.Message))
	}
	if len(body.Result) > maxCommandData {
		res.State = "failed"
		res.Error = "result too large"
	} else if len(body.Result) > 0 && string(body.Result) != "null" {
		raw, err := redact.JSON(body.Result)
		switch {
		case err != nil:
			res.State = "failed"
			res.Error = "invalid result"
		case len(raw) > maxCommandData:
			res.State = "failed"
			res.Error = "result too large"
		default:
			res.Result = raw
		}
	}
	return res
}

func truncateError(message string) string {
	if len(message) <= maxError {
		return message
	}
	end := maxError
	for !utf8.RuneStart(message[end]) {
		end--
	}
	return message[:end]
}

func (g *Gateway) wake(result CommandResult) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.waiters[result.ID]; c != nil {
		select {
		case c <- result:
		default:
		}
	}
}

func (g *Gateway) runSweeper(ctx context.Context, ticker clock.Ticker) {
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
			retries := g.retryHubCommands(ctx)
			var results []hubResult
			err := g.db.WriteLow(ctx, func(tx *db.Tx) error {
				var err error
				results, err = sweepCommands(ctx, tx, retries)
				if err != nil {
					return err
				}
				return g.runResultHandlers(ctx, tx, results)
			})
			if err != nil {
				if ctx.Err() == nil {
					g.log.WarnContext(ctx, "agent command sweep failed", "error", err)
				}
				continue
			}
			for _, result := range results {
				g.wake(result.result)
			}
		}
	}
}

func (g *Gateway) Prune(ctx context.Context, now, watermark time.Time) error {
	cfg, err := settings.Get(ctx, g.db.Reader())
	if err != nil {
		return err
	}
	cutoff := now.AddDate(0, 0, -cfg.RetentionCommandsD)
	if watermark.Before(cutoff) {
		cutoff = watermark
	}
	const chunk = 5000
	for {
		var removed int64
		err := g.db.WriteLow(ctx, func(tx *db.Tx) error {
			var err error
			removed, err = pruneCommands(ctx, tx, cutoff.UnixMilli(), chunk)
			return err
		})
		if err != nil || removed < chunk {
			return err
		}
	}
}
