package hostmetrics

import (
	"context"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/proto"
)

type ingestItem struct {
	session    gateway.Session
	peer       gateway.Peer
	replay     bool
	samples    []sample
	receivedMS int64
	revoked    bool
}

// maxIngestRows is about how many rows one batch may write: every other write of the hub waits for the transaction
// (S3-ING-3).
const maxIngestRows = 5000

// rows is the most rows the item can write.
func (item *ingestItem) rows() int {
	n := 0
	for _, obs := range item.samples {
		n += 1 + len(obs.disks) + len(obs.temps) + len(obs.fans) + len(obs.containers)
	}
	return n
}

func (s *Service) handleMetrics(_ context.Context, session gateway.Session, envelope proto.Envelope, done func(error)) error {
	now, peer := s.clock.Now(), session.Peer()
	msg, err := decodeMetrics(envelope.Data)
	if err != nil {
		s.warnHourly("message of server "+peer.ServerID, "metrics message refused", now)
		return err
	}
	for name := range msg.odd {
		s.warnHourly(name+" of server "+peer.ServerID, "metrics value the hub cannot read left out", now)
	}
	item := &ingestItem{session: session, peer: peer, replay: msg.replay, samples: msg.samples, receivedMS: now.UnixMilli()}
	batch, busy := s.live, &s.busyLive
	if msg.replay {
		batch, busy = s.replay, &s.busyReplay
	}
	err = batch.Add(item, func(err error) {
		if errors.Is(err, db.ErrDiskLow) || errors.Is(err, db.ErrBusy) {
			busy.Add(1)
		}
		if err == nil && item.revoked {
			err = gateway.ErrRevoked
		}
		done(err)
	})
	if err != nil {
		if errors.Is(err, db.ErrBusy) {
			busy.Add(1)
		}
		done(err)
	}
	return nil
}

type writeTally struct{ stored, duplicate, skipped uint64 }

func (s *Service) write(tx *db.Tx, items []*ingestItem) error {
	var tally writeTally
	working := make(map[string]latestObservation)
	for _, item := range items {
		err := item.session.Verify(tx.Context(), tx)
		item.revoked = errors.Is(err, gateway.ErrRevoked)
		if item.revoked {
			continue
		}
		if err != nil {
			return err
		}
		if err := s.writeItem(tx, item, working, &tally); err != nil {
			return err
		}
	}
	tx.AfterCommit(func() {
		s.stored.Add(tally.stored)
		s.duplicate.Add(tally.duplicate)
		s.skipped.Add(tally.skipped)
	})
	if len(working) > 0 {
		s.publishStateAfterCommit(tx, working)
	}
	return nil
}

func (s *Service) writeItem(tx *db.Tx, item *ingestItem, working map[string]latestObservation, tally *writeTally) error {
	ctx := tx.Context()
	scope := serverScope{workspace: item.peer.WorkspaceID, id: item.peer.ServerID}
	cfg, err := readServer(ctx, tx, scope)
	if err != nil {
		return err
	}
	diskLow := s.db.DiskLow()
	if diskLow && item.replay {
		return db.ErrDiskLow
	}
	state, err := readState(ctx, tx)
	if err != nil {
		return err
	}
	opts, err := settings.Get(ctx, tx)
	if err != nil {
		return err
	}
	window := newAdmissionWindow(tx.Now(), opts.RetentionRawH, state.rawPrunedBefore)
	last := s.lastObservation(item, working)
	if max(last.sample.ts, last.evaluation.lastTS) > window.ceiling {
		// From a clock that ran ahead: every sample would be older until that time comes (S3-THR-6).
		last = latestObservation{tokenGen: last.tokenGen}
	}
	var live []sample
	outside := 0
	for _, obs := range item.samples {
		if !window.allows(obs.ts) {
			outside++
			tally.skipped++
			continue
		}
		if diskLow {
			tally.skipped++
			if obs.ts <= last.evaluation.lastTS {
				continue
			}
			if obs, err = s.admitDetails(tx, scope, cfg, obs); err != nil {
				return err
			}
			live = append(live, obs)
			continue
		}
		crowded, err := sampleCrowded(ctx, tx, scope, obs.ts, cfg.sampleInterval)
		if err != nil {
			return err
		}
		if crowded {
			tally.skipped++
			continue
		}
		inserted, err := putMetric(ctx, tx, scope, raw, obs.metricRow)
		if err != nil {
			return err
		}
		if !inserted {
			tally.duplicate++
			continue
		}
		tally.stored++
		if obs, err = s.admitDetails(tx, scope, cfg, obs); err != nil {
			return err
		}
		if err := recordTiersAndDirty(tx, scope, state, obs); err != nil {
			return err
		}
		if !item.replay {
			live = append(live, obs)
		}
	}
	if item.replay {
		return nil
	}
	if err := applyLiveness(tx, scope, cfg, item.receivedMS, s.alerts.Resolve); err != nil {
		return err
	}
	newest := item.samples[len(item.samples)-1].ts
	skewed := last.clockSkew != nil
	last.clockSkew = nil
	if outside == len(item.samples) {
		skew := newest - item.receivedMS/1000
		last.clockSkew = &skew
	}
	if len(live) == 0 {
		if skewed || last.clockSkew != nil {
			working[scope.id] = last
		}
		return nil
	}
	for _, obs := range live {
		last.apply(obs, item.receivedMS)
	}
	if err := s.evaluate(ctx, tx, scope, cfg, &last, live, newest, item.receivedMS); err != nil {
		return err
	}
	last.dropUnreported(staleAfter(cfg))
	if observation := live[len(live)-1]; cfg.dockerEnabled && cfg.dockerHistory && !diskLow && observation.ts == newest {
		if err := recordContainers(ctx, tx, scope, &last.history, observation); err != nil {
			return err
		}
	}
	working[scope.id] = last
	return nil
}

// lastObservation returns the server's newest observation, with an evaluation the caller may change.
func (s *Service) lastObservation(item *ingestItem, working map[string]latestObservation) latestObservation {
	last, ok := working[item.peer.ServerID]
	if !ok {
		s.mu.RLock()
		last = s.latest[item.peer.ServerID]
		s.mu.RUnlock()
		last.evaluation, last.history = last.evaluation.clone(), last.history.clone()
	}
	if last.tokenGen != item.peer.TokenGen {
		return latestObservation{tokenGen: item.peer.TokenGen}
	}
	return last
}

// admitDetails applies the hub's mount, sensor and fan limits to a sample.
func (s *Service) admitDetails(tx *db.Tx, scope serverScope, cfg serverConfig, obs sample) (sample, error) {
	var err error
	if obs.disks, err = s.admitDisks(tx, scope, cfg, obs.disks); err != nil {
		return obs, err
	}
	if obs.temps, err = s.admitTemps(tx, scope, obs.temps); err != nil {
		return obs, err
	}
	obs.fans, err = s.admitFans(tx, scope, obs.fans)
	return obs, err
}

func recordTiersAndDirty(tx *db.Tx, scope serverScope, state metricsState, obs sample) error {
	ctx := tx.Context()
	m := time.Unix(obs.ts, 0).Truncate(time.Minute).Unix()
	for _, disk := range obs.disks {
		if err := mergeDiskMinute(ctx, tx, scope, diskRow{
			ts: m, mount: disk.Mount, usedSum: *disk.Used, availSum: *disk.Avail, totalMax: *disk.Total,
			pctMax: disk.pct(), inodesPctMax: disk.InodesPct, n: 1,
		}); err != nil {
			return err
		}
	}
	for _, temp := range obs.temps {
		if temp.C == nil {
			continue
		}
		milli := temp.milli()
		row := tempRow{ts: m, sensor: temp.Name, kind: temp.Kind, sum: milli, max: milli, n: 1}
		if err := mergeTempMinute(ctx, tx, scope, row); err != nil {
			return err
		}
	}
	for _, fan := range obs.fans {
		if fan.RPM == nil {
			continue
		}
		if err := mergeFanMinute(ctx, tx, scope, fanRow{ts: m, fan: fan.Name, sum: *fan.RPM, max: *fan.RPM, n: 1}); err != nil {
			return err
		}
	}
	if m <= state.minuteDone {
		return markDirty(ctx, tx, scope, m)
	}
	return nil
}
