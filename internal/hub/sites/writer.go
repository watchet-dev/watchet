package sites

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	triggerScheduled = 0
	triggerUncounted = 3
	applied          = "applied"
	storedUncounted  = "stored_uncounted"
	resultDropped    = "dropped"
)

type resultInput struct {
	workspace, id string
	rev           int64
	trigger       int
	offline       bool
	http          probe.Result
	tls           *probe.TLSResult
}

type resultOutcome struct {
	disposition string
	status      string
	check       Check
	target      SSLTarget
}

type resultCompletion struct {
	outcome resultOutcome
	err     error
}

type pendingResult struct {
	input   resultInput
	outcome resultOutcome
}

type resultWriter struct {
	batch     *db.Batcher[*pendingResult]
	clock     clock.Clock
	log       *slog.Logger
	engine    alerting.Opener
	dropped   atomic.Uint64
	warnMu    sync.Mutex
	warnAfter time.Time
}

func newResultWriter(d *db.DB, c clock.Clock, log *slog.Logger, engine alerting.Opener) *resultWriter {
	w := &resultWriter{clock: c, log: log, engine: engine}
	w.batch = db.NewBatcher(d, db.BatcherOptions{
		Name: "site_results", FlushEvery: time.Second, MaxRows: 50, QueueCap: 2000,
	}, w.flush)
	return w
}

func (w *resultWriter) add(ctx context.Context, input resultInput) (<-chan resultCompletion, error) {
	pending := &pendingResult{input: input}
	done := make(chan resultCompletion, 1)
	err := w.batch.Add(pending, func(err error) {
		if err != nil {
			w.log.ErrorContext(ctx, "could not store check result", "id", input.id)
			done <- resultCompletion{err: err}
			return
		}
		done <- resultCompletion{outcome: pending.outcome}
	})
	if err != nil {
		if errors.Is(err, db.ErrBusy) || errors.Is(err, db.ErrClosed) {
			w.recordDrop(ctx)
		}
		return nil, err
	}
	return done, nil
}

func (w *resultWriter) recordDrop(ctx context.Context) {
	w.dropped.Add(1)
	w.warnMu.Lock()
	defer w.warnMu.Unlock()
	now := w.clock.Now()
	if !now.Before(w.warnAfter) {
		w.warnAfter = now.Add(time.Minute)
		w.log.WarnContext(ctx, "check result dropped")
	}
}

func (w *resultWriter) flush(tx *db.Tx, pending []*pendingResult) error {
	for _, row := range pending {
		outcome, err := w.apply(tx.Context(), tx, row.input)
		if err != nil {
			return err
		}
		row.outcome = outcome
	}
	return nil
}

func (w *resultWriter) apply(ctx context.Context, tx *db.Tx, row resultInput) (resultOutcome, error) {
	ws, err := workspaces.ByID(ctx, tx, row.workspace)
	if errors.Is(err, db.ErrNotFound) || err == nil && ws.Status != workspaces.Active {
		return resultOutcome{disposition: resultDropped}, nil
	}
	if err != nil {
		return resultOutcome{}, err
	}
	if row.tls != nil {
		return w.applyTLS(ctx, tx, ws, row)
	}
	return w.applyHTTP(ctx, tx, ws, row)
}

func (w *resultWriter) applyHTTP(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, row resultInput) (resultOutcome, error) {
	s, err := readSite(ctx, tx, ws.ID, row.id)
	if errors.Is(err, db.ErrNotFound) {
		return resultOutcome{disposition: resultDropped}, nil
	}
	if err != nil {
		return resultOutcome{}, err
	}
	res := row.http
	check := Check{
		TSMS: res.StartMS, Trigger: row.trigger, IntervalS: s.IntervalS, OK: res.OK,
		StatusCode: res.StatusCode, LatencyMS: res.LatencyMS, Error: res.Error,
	}
	next, disposition := s.State, applied
	var actions []alertAction
	if row.offline && !res.OK {
		check.Error = hubOffline
	}
	if s.Paused || s.ConfigRev != row.rev || row.offline && !res.OK || probe.Unavailable(res.Error) {
		check.Trigger, disposition = triggerUncounted, storedUncounted
	} else {
		next, actions = advanceState(s.State, s, res)
		if check.Trigger == triggerScheduled {
			next.LastCountedMS = &res.StartMS
		}
	}
	check, stored, err := keepCheck(ctx, tx, ws.ID, s.ID, check)
	if err != nil {
		return resultOutcome{}, err
	}
	next.LastCheckMS, next.LastOK, next.LastLatencyMS = &check.TSMS, &check.OK, &check.LatencyMS
	next.LastStatusCode, next.LastError = &check.StatusCode, check.Error
	if next.Status != s.Status {
		next.StatusSinceMS, err = appendStatus(ctx, tx, ws.ID, s.ID, next.Status)
		if err != nil {
			return resultOutcome{}, err
		}
	}
	if err := saveState(ctx, tx, ws.ID, s.ID, next); err != nil {
		return resultOutcome{}, err
	}
	for _, action := range actions {
		if err := applyAlert(ctx, tx, w.engine, action.open, siteEvent(ws.ID, ws.Slug, s, action)); err != nil {
			return resultOutcome{}, err
		}
	}
	if !stored {
		disposition = resultDropped
	}
	return resultOutcome{disposition: disposition, status: next.Status, check: check}, nil
}

func keepCheck(ctx context.Context, tx *db.Tx, ws, id string, check Check) (Check, bool, error) {
	start := check.TSMS
	for offset := range int64(11) {
		check.TSMS = start + offset
		stored, err := insertResultCheck(ctx, tx, ws, id, check)
		if err != nil || stored {
			return check, stored, err
		}
	}
	check.TSMS = start
	return check, false, nil
}

func (w *resultWriter) applyTLS(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, row resultInput) (resultOutcome, error) {
	t, err := readTarget(ctx, tx, ws.ID, row.id)
	if errors.Is(err, db.ErrNotFound) || err == nil && (!t.Enabled || t.Rev != row.rev) {
		return resultOutcome{disposition: resultDropped}, nil
	}
	if err != nil {
		return resultOutcome{}, err
	}
	linked, err := targetLinked(ctx, tx, ws.ID, t.ID)
	if err != nil {
		return resultOutcome{}, err
	}
	cfg, err := settings.Get(ctx, tx)
	if err != nil {
		return resultOutcome{}, err
	}
	target, actions := evaluateTLS(t, *row.tls, tx.Now(), warnDays(t, cfg), cfg.SSLCritD, linked, row.offline)
	if err := saveTLSResult(ctx, tx, ws.ID, target); err != nil {
		return resultOutcome{}, err
	}
	// A certificate whose sites are all paused can be checked by hand, but no later check would close its alert.
	watched, err := targetWatched(ctx, tx, ws.ID, t.ID)
	if err != nil {
		return resultOutcome{}, err
	}
	for _, action := range actions {
		if action.open && !watched {
			continue
		}
		if err := applyAlert(ctx, tx, w.engine, action.open, sslEvent(ws.ID, ws.Slug, target, action)); err != nil {
			return resultOutcome{}, err
		}
	}
	return resultOutcome{disposition: applied, target: target}, nil
}

func (w *resultWriter) setPaused(ctx context.Context, tx *db.Tx, ws, id string, pause bool) error {
	s, err := readSite(ctx, tx, ws, id)
	if err != nil || s.Paused == pause {
		return err
	}
	if pause {
		if err := w.engine.ResolveAll(ctx, tx, "site", id, "paused"); err != nil {
			return err
		}
		s.Status = paused
	} else {
		s.Status, s.ConsecutiveFails, s.ConsecutiveSlow = unknown, 0, 0
	}
	s.StatusSinceMS, err = appendStatus(ctx, tx, ws, id, s.Status)
	if err != nil {
		return err
	}
	if err := setPauseFlag(ctx, tx, ws, id, pause); err != nil {
		return err
	}
	return saveState(ctx, tx, ws, id, s.State)
}
