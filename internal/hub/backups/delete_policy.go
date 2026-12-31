package backups

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func (p *storagePolicy) remove(ctx context.Context, repo policyRepo, objects repoObjects, ref objectRef) error {
	st := p.track(repo)
	if err := st.files.LockContext(ctx); err != nil {
		return err
	}
	defer st.files.Unlock()
	if ref.kind == "locks" {
		freed, trashed, err := objects.removeLock(ctx, ref)
		if notExist(err) {
			return nil
		}
		if errors.Is(err, errNotRegular) {
			return forbiddenStorage
		}
		if err != nil {
			return err
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		st.used = max(0, st.used-freed)
		st.trash += trashed
		st.change()
		return nil
	}
	info, err := objects.stat(ctx, ref)
	if notExist(err) {
		return nil
	}
	if errors.Is(err, errNotRegular) {
		return forbiddenStorage
	}
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	size := info.charge()
	now := p.storage.clock.Now()
	p.mu.Lock()
	window, used := st.window, st.used
	p.mu.Unlock()
	if !window.open(now.UnixMilli()) {
		return p.unexpected(ctx, repo, "Backup object deletion refused outside a maintenance window")
	}
	if ref.kind == "snapshots" && info.received.After(now.AddDate(0, 0, -p.config.MinKeepDays)) {
		return p.unexpected(ctx, repo, "Backup snapshot deletion refused before the minimum retention age")
	}
	if p.storage.deletesFinal(repo.place) {
		return forbiddenStorage // told by backup_bucket_unversioned
	}
	if ref.kind == "snapshots" {
		outdated, err := p.outdatedMaintenance(ctx, p.storage.db.Reader(), repo, window.command)
		if err != nil {
			return err
		}
		if outdated {
			return forbiddenStorage // the hub's own command, so no alert (S5-RET-2)
		}
	}
	if !window.allowed {
		if window.held {
			return forbiddenStorage
		}
		if window.overBrake(used, size) {
			return p.brake(ctx, st, repo, window.command)
		}
	}
	trashDelta, err := objects.trash(ctx, ref, info, now)
	if err != nil {
		return err
	}
	if p.countDeleted(st, window.command, size, trashDelta) {
		if err := p.flush(ctx); err != nil {
			slog.WarnContext(ctx, "deleted bytes of a backup repository were not saved", "repo_id", repo.id, "error", err)
		}
	}
	return nil
}

// countDeleted counts an accepted delete and tells whether the database is too far behind: a killed hub starts with what
// is saved, and the brake must not forget more than a small cleanup (S5-POL-5).
func (p *storagePolicy) countDeleted(st *repositoryState, command string, size, trashDelta int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	st.used = max(0, st.used-size)
	st.trash = max(0, st.trash+trashDelta)
	st.change()
	if st.window.command != command {
		return false
	}
	st.window.deletedBytes += size
	return st.window.deletedBytes-st.window.savedBytes >= minimumBrakeBytes
}

func repoAlert(repo policyRepo, kind, reason string, now time.Time) alerting.Event {
	return alerting.Event{
		WorkspaceID: repo.workspace, SourceID: repo.id, SourceType: "backup_repo", SourceName: repo.name,
		Kind: kind, Severity: alerting.Critical, Reason: reason, URL: "/w/" + repo.slug + "/backups?repo=" + repo.id, At: now,
	}
}

func (p *storagePolicy) unexpected(ctx context.Context, repo policyRepo, reason string) error {
	err := p.storage.db.Write(ctx, func(tx *db.Tx) error {
		now := tx.Now()
		emit, err := recordUnexpectedDelete(ctx, tx, repo.id, now.UnixMilli(), now.Add(-time.Hour).UnixMilli())
		if err != nil || !emit {
			return err
		}
		return p.alerts.Notify(ctx, tx, repoAlert(repo, "backup_unexpected_delete", reason, now))
	})
	if err != nil {
		return err
	}
	return forbiddenStorage
}

func (p *storagePolicy) brake(ctx context.Context, st *repositoryState, repo policyRepo, command string) error {
	if err := p.storage.db.Write(ctx, func(tx *db.Tx) error {
		emit, err := holdWindow(ctx, tx, repo.id, command)
		if err != nil || !emit {
			return err
		}
		reason := fmt.Sprintf("Backup maintenance for %s reached the deletion limit", repo.name)
		return p.alerts.Notify(ctx, tx, repoAlert(repo, "backup_mass_delete", reason, tx.Now()))
	}); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if st.window.command == command {
		st.window.held = true
	}
	return forbiddenStorage
}
