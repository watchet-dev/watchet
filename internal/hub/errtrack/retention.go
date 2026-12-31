package errtrack

import (
	"context"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
)

const pruneLimit = 5000

// RegisterMaintenance installs the hourly retention task and workspace purge hook.
func (s *Service) RegisterMaintenance(m *maintenance.Service) error {
	return errors.Join(m.Register(maintenance.Task{Name: "errors", Prune: s.prune}),
		m.RegisterPurge("errors", s.purgeWorkspace))
}

func (s *Service) prune(ctx context.Context, now, _ time.Time) error {
	if err := s.chunks(ctx, func(tx *db.Tx) (int64, error) {
		return deleteChunk(ctx, tx, expiredLedger, now.Add(-24*time.Hour).UnixMilli(), pruneLimit)
	}); err != nil {
		return err
	}
	projects, err := maintenanceProjects(ctx, s.db.Reader(), "")
	if err != nil {
		return err
	}
	for _, p := range projects {
		if p.deleted {
			err = s.purgeProject(ctx, p.scope)
		} else {
			err = s.pruneProject(ctx, p.scope, now)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) pruneProject(ctx context.Context, scope projectScope, now time.Time) error {
	steps := []func(context.Context, *db.Tx, projectScope, int64, bool) (int64, error){
		pruneEventChunk, pruneCountChunk, pruneProjectCounts, pruneReleases, pruneIssueChunk,
	}
	for _, step := range steps {
		if err := s.chunks(ctx, func(tx *db.Tx) (int64, error) {
			p, err := readProject(ctx, tx, scope)
			if errors.Is(err, db.ErrNotFound) {
				return 0, nil
			}
			if err != nil {
				return 0, err
			}
			cutoff := now.AddDate(0, 0, -p.retentionDays).UnixMilli()
			return step(ctx, tx, scope, cutoff, false)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) purgeProject(ctx context.Context, scope projectScope) error {
	steps := []func(context.Context, *db.Tx, projectScope, int64, bool) (int64, error){
		pruneEventChunk, pruneCountChunk, pruneHashChunk, pruneIssueChunk, pruneProjectLedger,
	}
	for _, step := range steps {
		if err := s.chunks(ctx, func(tx *db.Tx) (int64, error) { return step(ctx, tx, scope, 0, true) }); err != nil {
			return err
		}
	}
	if err := s.db.WriteLow(db.WithOp(ctx, "errors_purge_project"), func(tx *db.Tx) error {
		return removeProject(ctx, tx, scope)
	}); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.buckets, scope)
	delete(s.refusals, scope)
	s.mu.Unlock()
	return nil
}

func (s *Service) purgeWorkspace(ctx context.Context, workspace string) error {
	if err := s.db.WriteLow(db.WithOp(ctx, "errors_mark_workspace"), func(tx *db.Tx) error {
		return markWorkspaceProjects(ctx, tx, workspace)
	}); err != nil {
		return err
	}
	projects, err := maintenanceProjects(ctx, s.db.Reader(), workspace)
	if err != nil {
		return err
	}
	for _, p := range projects {
		if p.deleted {
			if err := s.purgeProject(ctx, p.scope); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) chunks(ctx context.Context, step func(*db.Tx) (int64, error)) error {
	for {
		var changed int64
		err := s.db.WriteLow(db.WithOp(ctx, "errors_prune_chunk"), func(tx *db.Tx) error {
			var err error
			changed, err = step(tx)
			return err
		})
		if err != nil || changed == 0 {
			return err
		}
	}
}

// DeleteProject marks a live project for asynchronous deletion inside the caller's audited transaction.
func (s *Service) DeleteProject(ctx context.Context, tx *db.Tx, workspace, id string) error {
	scope := projectScope{workspace, id}
	if s.alerts != nil {
		if _, err := readProject(ctx, tx, scope); err != nil {
			return err
		}
		if err := s.alerts.ResolveAll(ctx, tx, alertSource, id, "deleted"); err != nil {
			return err
		}
	}
	return markProject(ctx, tx, scope)
}

// DeleteIssue deletes an issue and its dependent rows inside the caller's audited transaction.
func (s *Service) DeleteIssue(ctx context.Context, tx *db.Tx, workspace, project, id string) error {
	scope := projectScope{workspace, project}
	if _, err := readIssue(ctx, tx, scope, id); err != nil {
		return err
	}
	return removeIssue(ctx, tx, scope, id)
}
