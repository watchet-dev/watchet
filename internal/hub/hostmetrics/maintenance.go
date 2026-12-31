package hostmetrics

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

const pruneLimit = 5000

type pruneCutoffs struct{ raw, minute, hour, containerHour int64 }

func (s *Service) prune(ctx context.Context, now, watermark time.Time) error {
	var cutoff pruneCutoffs
	var scopes []serverScope
	var firstRemoved int64
	err := s.db.WriteLow(db.WithOp(ctx, "metrics_prune_boundary"), func(tx *db.Tx) error {
		var err error
		cutoff, err = establishPruneCutoffs(ctx, tx, now, watermark)
		if err != nil {
			return err
		}
		scopes, err = allServerScopes(ctx, tx)
		if err != nil || len(scopes) == 0 {
			return err
		}
		firstRemoved, err = pruneChunk(ctx, tx, pruneQueries[0], scopes[0], cutoff.raw)
		return err
	})
	if err != nil {
		return err
	}
	for scopeIndex, scope := range scopes {
		cuts := [...]int64{cutoff.raw, cutoff.minute, cutoff.hour, cutoff.minute, cutoff.hour, cutoff.minute, cutoff.hour, cutoff.minute, cutoff.containerHour, cutoff.minute, cutoff.hour}
		for i, query := range pruneQueries {
			if scopeIndex == 0 && i == 0 && firstRemoved < pruneLimit {
				continue
			}
			if err := s.pruneChunks(ctx, scope, query, cuts[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

func establishPruneCutoffs(ctx context.Context, tx *db.Tx, now, watermark time.Time) (pruneCutoffs, error) {
	cfg, err := settings.Get(ctx, tx)
	if err != nil {
		return pruneCutoffs{}, err
	}
	state, err := readState(ctx, tx)
	if err != nil {
		return pruneCutoffs{}, err
	}
	dirty, err := oldestDirtyMinute(ctx, tx)
	if err != nil {
		return pruneCutoffs{}, err
	}
	r := now.Add(-time.Duration(cfg.RetentionRawH) * time.Hour).Truncate(time.Minute).Unix()
	raw := min(r, state.minuteDone)
	if dirty != nil {
		raw = min(raw, *dirty)
	}
	state.rawPrunedBefore = max(state.rawPrunedBefore, raw)
	if err := saveState(ctx, tx, state); err != nil {
		return pruneCutoffs{}, err
	}
	minute := min(now.AddDate(0, 0, -cfg.Retention1mD).Unix(), hourStart(state.rawPrunedBefore), watermark.Unix())
	if dirty != nil {
		minute = min(minute, hourStart(*dirty))
	}
	hour := now.AddDate(0, 0, -cfg.Retention1hD).Unix()
	return pruneCutoffs{raw, minute, hour, now.AddDate(0, 0, -cfg.RetentionContainers1hD).Unix()}, nil
}

func (s *Service) pruneChunks(ctx context.Context, scope serverScope, query string, cutoff int64) error {
	for {
		var removed int64
		err := s.db.WriteLow(db.WithOp(ctx, "metrics_prune"), func(tx *db.Tx) error {
			var err error
			removed, err = pruneChunk(ctx, tx, query, scope, cutoff)
			return err
		})
		if err != nil || removed < pruneLimit {
			return err
		}
	}
}

func (s *Service) purgeServer(ctx context.Context, tx *db.Tx, id string) error {
	if err := purgeMetricRows(ctx, tx, id); err != nil {
		return err
	}
	s.removeStateAfterCommit(tx, id)
	s.forgetTrackedAfterCommit(tx, id)
	return nil
}
