package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/internal/redact"
)

var commandID = regexp.MustCompile("(?i)^[0-7][0123456789ABCDEFGHJKMNPQRSTVWXYZ]{25}$")

// maxWaiting bounds one queue. The jobs of every source of a server, at most 100, can be due at one time or arrive at
// once after an outage, and a refused backup is not retried before its next slot.
const maxWaiting = 128

type Output interface {
	New(string, *string, any) (proto.Envelope, error)
	Send(context.Context, proto.Envelope) error
	Durable(context.Context, proto.Envelope) error
}

type Runner struct {
	mu       sync.Mutex
	ctx      context.Context
	dir      string
	clock    clock.Clock
	registry *Registry
	output   Output
	entries  map[string]*entry
	running  map[string]bool
	slots    chan struct{}
	queues   map[string]*commandQueue
	sequence uint64
}

func Open(ctx context.Context, dir string, c clock.Clock, registry *Registry, out Output) (*Runner, error) {
	registry.freeze()
	r := &Runner{
		ctx: ctx, dir: filepath.Join(dir, "journal"), clock: c, registry: registry, output: out,
		entries: make(map[string]*entry), running: make(map[string]bool), slots: make(chan struct{}, 4),
		queues: make(map[string]*commandQueue),
	}
	if err := r.readJournal(); err != nil {
		return nil, err
	}
	entries := make([]*entry, 0, len(r.entries))
	for _, e := range r.entries {
		if e.State == "started" {
			entries = append(entries, e)
		}
	}
	slices.SortFunc(entries, bySequence)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range entries {
		spec := registry.specs[e.Name]
		if e.Result != nil || spec.Recovery != Rerun || spec.Queue == "" && len(r.slots) == cap(r.slots) ||
			e.TimeoutS < 1 || !proto.IsObject(e.Args) {
			r.settle(e)
			continue
		}
		e.recovered = true
		if spec.Queue != "" {
			r.enqueue(e, spec)
		} else {
			r.slots <- struct{}{}
			r.launch(ctx, e, spec, time.Time{})
		}
	}
	return r, nil
}

// settle reports a command that does not run again after a restart: its journaled result, else that it was interrupted.
// A failed write (a full disk) is tried again in the background and does not keep the agent from starting (S1-AGT-11).
func (r *Runner) settle(e *entry) {
	interrupted := resultError(proto.CodeInternal, "interrupted by agent restart")
	r.running[e.ID] = true
	if e.Result != nil && r.publish(e) == nil || e.Result == nil && r.complete(e, nil, interrupted) == nil {
		delete(r.running, e.ID)
		return
	}
	go r.finish(e, nil, interrupted, func() {})
}

func (r *Runner) Handle(frame proto.Envelope) {
	if r.ctx.Err() != nil || !commandID.MatchString(frame.ID) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.handle(frame); err != nil {
		slog.Error("agent command", "error", err)
	}
}

func (r *Runner) handle(frame proto.Envelope) error {
	if e := r.entries[frame.ID]; e != nil {
		switch {
		case e.Result != nil:
			return r.publish(e)
		case r.running[e.ID]:
			return r.live("command_ack", e.ID, proto.CommandAck{})
		default:
			return errors.New("command journal entry has no active execution")
		}
	}
	var request proto.Command
	if json.Unmarshal(frame.Data, &request) != nil || !commandName.MatchString(request.Name) ||
		!proto.IsObject(request.Args) || request.TimeoutS < 1 || request.TimeoutS > 86400 {
		return proto.ErrBadMessage
	}
	spec, known := r.registry.specs[request.Name]
	r.sequence++
	e := &entry{
		ID: frame.ID, Name: request.Name, State: "started", Sequence: r.sequence, StartedAt: r.clock.Now().Unix(),
		Args: request.Args, TimeoutS: request.TimeoutS,
	}
	if !known {
		return r.reject(e, resultError(proto.CodeUnknownCommand, "unknown command"))
	}
	if spec.Queue != "" {
		if queue := r.queues[spec.Queue]; queue != nil && len(queue.waiting) >= maxWaiting {
			return r.reject(e, resultError(proto.CodeBusy, "agent busy"))
		}
		if err := r.save(e); err != nil {
			return r.refuse(e, unwritable(err), err)
		}
		r.enqueue(e, spec)
		return nil
	}
	select {
	case r.slots <- struct{}{}:
	default:
		return r.reject(e, resultError(proto.CodeBusy, "agent busy"))
	}
	if err := r.save(e); err != nil {
		<-r.slots
		return r.refuse(e, unwritable(err), err)
	}
	r.launch(r.ctx, e, spec, time.Time{})
	return nil
}

// reject ends a command that never runs. A failed write does not leave the hub without an answer: a journaled result is
// published in the background, one that could not be journaled goes out at once.
func (r *Runner) reject(e *entry, failure *proto.ResultError) error {
	err := r.complete(e, nil, failure)
	if err == nil {
		return nil
	}
	if r.entries[e.ID] == nil {
		return r.refuse(e, failure, err)
	}
	r.running[e.ID] = true
	go r.finish(e, nil, failure, func() {})
	return err
}

func unwritable(err error) *proto.ResultError {
	return resultError(proto.CodeInternal, "cannot write the command journal: "+err.Error())
}

// refuse answers a command whose journal entry could not be written, so nothing ran. The answer skips the spool, which
// lies on the same disk (S1-AGT-9).
func (r *Runner) refuse(e *entry, failure *proto.ResultError, cause error) error {
	// A write that failed after its rename left the file: after a restart the refused command would run.
	_ = os.Remove(filepath.Join(r.dir, e.ID+".json"))
	frame, err := r.resultFrame(e, nil, failure)
	if err == nil {
		err = r.output.Send(r.ctx, frame)
	}
	return errors.Join(cause, err)
}

func (r *Runner) ack(e *entry) {
	if err := r.live("command_ack", e.ID, proto.CommandAck{}); err != nil {
		slog.Debug("command ack dropped", "error", err)
	}
}

func (r *Runner) launch(parent context.Context, e *entry, spec Spec, lastProgress time.Time) {
	r.running[e.ID] = true
	if e.recovered {
		parent = WithRecovery(parent)
	}
	ctx, cancel := clock.WithTimeout(parent, r.clock, time.Duration(e.TimeoutS)*time.Second)
	if spec.Queue == "" {
		r.ack(e)
	}
	go func() {
		defer cancel()
		// Both the handler and the journal write must finish before this slot
		// can be reused. A handler can still be running after a timeout.
		var remaining atomic.Int32
		remaining.Store(2)
		release := func() {
			if remaining.Add(-1) == 0 {
				r.mu.Lock()
				<-r.slots
				if spec.Queue != "" {
					r.queues[spec.Queue].active = false
				}
				r.startQueued()
				r.mu.Unlock()
			}
		}
		result, failure := r.execute(ctx, e, spec, release, lastProgress)
		r.finish(e, result, failure, release)
	}()
}

// finish journals and spools the result, retrying a failed journal or spool write
// without rerunning the handler. The command stays running (a redelivery gets
// command_ack) and keeps its slot until the result is spooled or the agent stops.
func (r *Runner) finish(e *entry, result any, failure *proto.ResultError, release func()) {
	delay := 100 * time.Millisecond
	var logged time.Time
	for {
		r.mu.Lock()
		if r.ctx.Err() != nil {
			delete(r.running, e.ID)
			r.mu.Unlock()
			release()
			return
		}
		var err error
		if saved := r.entries[e.ID]; saved != nil && saved.Result != nil {
			// Journaled already: only the spool write is left, with the same envelope (S1-AGT-10).
			err = r.publish(saved)
		} else {
			err = r.complete(e, result, failure)
		}
		if err == nil || r.entries[e.ID] == nil {
			delete(r.running, e.ID)
			r.mu.Unlock()
			if err != nil {
				slog.Error("publish command result", "error", err)
			}
			release()
			return
		}
		r.mu.Unlock()
		// Once an hour: a disk can stay full for days, and the log often lies on it.
		if now := r.clock.Now(); logged.IsZero() || now.Sub(logged) >= time.Hour {
			logged = now
			slog.Error("journal or spool command result, will retry", "error", err)
		}
		if r.clock.Sleep(r.ctx, delay) != nil {
			continue // the next pass sees the stopped context and releases
		}
		delay = min(delay*2, 5*time.Second)
	}
}

type execution struct {
	result any
	err    error
}

func (r *Runner) execute(ctx context.Context, e *entry, spec Spec, handlerFinished func(), last time.Time) (any, *proto.ResultError) {
	updates := make(chan json.RawMessage, 1)
	var progressMu sync.Mutex
	progress := func(value any) {
		if ctx.Err() != nil {
			return
		}
		data, err := json.Marshal(value)
		if err != nil || !proto.IsObject(data) {
			return
		}
		progressMu.Lock()
		defer progressMu.Unlock()
		select {
		case <-updates:
		default:
		}
		updates <- data
	}
	returned := make(chan execution, 1)
	go func() {
		result, err := spec.Run(ctx, e.Args, progress)
		handlerFinished()
		returned <- execution{result, err}
	}()
	var pending json.RawMessage
	var timer clock.Timer
	var tick <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	send := func(raw json.RawMessage) {
		if err := r.live("command_progress", e.ID, raw); err != nil {
			slog.Debug("command progress dropped", "error", err)
		}
		last = r.clock.Now()
	}
	for {
		select {
		case <-ctx.Done():
			return nil, resultError(proto.CodeTimeout, "command timed out")
		case done := <-returned:
			if ctx.Err() != nil {
				return nil, resultError(proto.CodeTimeout, "command timed out")
			}
			var bad BadArgs
			switch {
			case errors.As(done.err, &bad):
				return nil, resultError(proto.CodeBadArgs, bad.Error())
			case done.err != nil:
				return nil, resultError(proto.CodeInternal, done.err.Error())
			default:
				return done.result, nil
			}
		case update := <-updates:
			if tick != nil {
				pending = update
				continue
			}
			delay := 5*time.Second - r.clock.Now().Sub(last)
			if e.Name == "agent.update" || last.IsZero() || delay <= 0 {
				send(update)
				continue
			}
			pending = update
			timer = r.clock.NewTimer(delay)
			tick = timer.C()
		case <-tick:
			select {
			case pending = <-updates:
			default:
			}
			send(pending)
			tick = nil
		}
	}
}

func resultError(code, message string) *proto.ResultError {
	clean := redact.String(message)
	if len(clean) > 500 {
		end := 500
		for clean[end]&0xc0 == 0x80 {
			end--
		}
		clean = clean[:end]
	}
	return &proto.ResultError{Code: code, Message: clean}
}

func (r *Runner) live(typ, id string, data any) error {
	frame, err := r.output.New(typ, &id, data)
	if err != nil {
		return err
	}
	return r.output.Send(r.ctx, frame)
}

func (r *Runner) resultFrame(e *entry, value any, failure *proto.ResultError) (proto.Envelope, error) {
	data, err := json.Marshal(value)
	if err != nil || len(data) > 64<<10 {
		data = nil
		failure = resultError(proto.CodeInternal, "invalid command result")
	}
	result := proto.CommandResult{
		Name: e.Name, OK: failure == nil, StartedAt: e.StartedAt,
		FinishedAt: r.clock.Now().Unix(), Result: data, Error: failure,
	}
	frame, err := r.output.New("command_result", &e.ID, result)
	if err != nil {
		return proto.Envelope{}, err
	}
	frame.Data, err = redact.JSON(frame.Data)
	return frame, err
}

func (r *Runner) complete(e *entry, value any, failure *proto.ResultError) error {
	frame, err := r.resultFrame(e, value, failure)
	if err != nil {
		return err
	}
	finished := *e
	finished.Result = &frame
	finished.Args = nil
	if err := r.save(&finished); err != nil {
		return err
	}
	return r.publish(&finished)
}

func (r *Runner) publish(e *entry) error {
	if err := r.output.Durable(r.ctx, *e.Result); err != nil {
		return err
	}
	if e.State == "done" {
		return nil
	}
	done := *e
	done.State = "done"
	return r.save(&done)
}
