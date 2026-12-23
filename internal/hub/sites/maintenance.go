package sites

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/windows"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const maintenanceChunk = 5000

// RegisterMaintenance binds hourly rollup, retention, purge and workspace lifecycle.
func (s *Service) RegisterMaintenance(m *maintenance.Service, ws *workspaces.Service) error {
	return errors.Join(m.Register(maintenance.Task{Name: "sites", Rollup: s.rollup, Prune: s.prune}),
		m.RegisterPurge("sites", s.purgeWorkspace), ws.OnStatusChange(s.workspaceChanged))
}

func (s *Service) rollup(ctx context.Context, tx *db.Tx, start time.Time) error {
	end := start.Add(time.Hour)
	workspaces, err := historyWorkspaces(ctx, tx)
	if err != nil {
		return err
	}
	for _, ws := range workspaces {
		sites, err := historySites(ctx, tx, ws, end.UnixMilli())
		if err != nil {
			return err
		}
		cover, err := windows.CoverOf(ctx, tx, ws, windows.Site, start.UnixMilli(), end.UnixMilli())
		if err != nil {
			return err
		}
		for _, site := range sites {
			hour, err := computeHour(ctx, tx, ws, site, start, end, cover.For(site.ID))
			if err != nil {
				return err
			}
			if err := putHour(ctx, tx, ws, site.ID, hour); err != nil {
				return err
			}
		}
	}
	return s.backfill(ctx, tx, start)
}

// backfill fills histograms of hours rolled up before migration 0011 (S2-UP-7) until a run finds no more to do.
func (s *Service) backfill(ctx context.Context, tx *db.Tx, start time.Time) error {
	s.backfillMu.Lock()
	defer s.backfillMu.Unlock()
	if s.backfillDone {
		return nil
	}
	cfg, err := settings.Get(ctx, tx)
	if err != nil {
		return err
	}
	next, n, err := backfillHists(ctx, tx, start.AddDate(0, 0, -cfg.RetentionChecksD).Unix(), s.backfillAt)
	if err != nil {
		return err
	}
	// The cursor moves only after the transaction commits; a rolled-back run repeats its batch.
	tx.AfterCommit(func() {
		s.backfillMu.Lock()
		s.backfillAt, s.backfillDone = next, n < backfillBatch
		s.backfillMu.Unlock()
	})
	return nil
}

func (s *Service) prune(ctx context.Context, now, mark time.Time) error {
	q := s.db.Reader()
	cfg, err := settings.Get(ctx, q)
	if err != nil {
		return err
	}
	workspaces, err := historyWorkspaces(ctx, q)
	if err != nil {
		return err
	}
	if err := s.pruneLookups(ctx, now); err != nil {
		return err
	}
	raw := minTime(now.AddDate(0, 0, -cfg.RetentionChecksD), mark.Add(-historyLookback)).UnixMilli()
	long := minTime(now.AddDate(0, 0, -cfg.RetentionChecks1hD), mark).UnixMilli()
	for _, ws := range workspaces {
		sites, err := historySites(ctx, q, ws, math.MaxInt64)
		if err != nil {
			return err
		}
		for _, site := range sites {
			if err := s.pruneSite(ctx, ws, site.ID, raw, long); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) pruneSite(ctx context.Context, ws, id string, raw, long int64) error {
	for _, op := range []struct {
		query  string
		cutoff int64
	}{{pruneRawChecks, raw}, {pruneHourlyChecks, long / 1000}, {pruneStatuses, long}} {
		if err := s.deleteChunks(ctx, op.query, id, ws, op.cutoff, maintenanceChunk); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) purgeWorkspace(ctx context.Context, ws string) error {
	q := s.db.Reader()
	due, err := workspacePurgeDue(ctx, q, ws, s.clock.Now().UnixMilli())
	if err != nil || !due {
		return err
	}
	items, err := historySites(ctx, q, ws, math.MaxInt64)
	if err != nil {
		return err
	}
	for _, site := range items {
		for _, query := range []string{purgeRawChecks, purgeHourlyChecks, purgeStatuses} {
			if err := s.deleteChunks(ctx, query, site.ID, ws, maintenanceChunk); err != nil {
				return err
			}
		}
	}
	for _, query := range []string{purgeLinks, purgeSiteStates, purgeSites, purgeTargets} {
		if err := s.deleteChunks(ctx, query, ws, maintenanceChunk); err != nil {
			return err
		}
	}
	s.scopesMu.Lock()
	defer s.scopesMu.Unlock()
	for key, scope := range s.scopes {
		if scope.workspace == ws {
			delete(s.scopes, key)
		}
	}
	return nil
}

func (s *Service) deleteChunks(ctx context.Context, query string, args ...any) error {
	for {
		var deleted int64
		err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
			var err error
			deleted, err = deleteMaintenanceChunk(ctx, tx, query, args...)
			return err
		})
		if err != nil || deleted < maintenanceChunk {
			return err
		}
	}
}

func (s *Service) workspaceChanged(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, _, to workspaces.Status) error {
	if err := advanceWorkspaceRevisions(ctx, tx, ws.ID); err != nil {
		return err
	}
	sites, err := workspaceSitePlans(ctx, tx, ws.ID, to == workspaces.Active)
	if err != nil {
		return err
	}
	targets, err := workspaceTLSScopes(ctx, tx, ws.ID, "", to == workspaces.Active)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	tx.AfterCommit(func() {
		for _, plan := range append(sites, targets...) {
			s.configure(ctx, plan.key, plan.scope, time.Time{}, false)
		}
	})
	return nil
}
