package backups

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func (p *storagePolicy) remove(ctx context.Context, repo policyRepo, path, kind, name string) error {
	st := p.track(repo)
	if err := st.files.LockContext(ctx); err != nil {
		return err
	}
	defer st.files.Unlock()
	root, err := os.OpenRoot(filepath.Dir(p.storage.root))
	if err != nil {
		return err
	}
	defer root.Close()
	src := filepath.Join("restic", path)
	info, err := root.Lstat(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return forbiddenStorage
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	size := info.Size()
	if kind == "locks" {
		if err := root.Remove(src); err != nil {
			return err
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		st.used = max(0, st.used-size)
		st.change()
		return nil
	}
	now := p.storage.clock.Now()
	p.mu.Lock()
	window := st.window
	p.mu.Unlock()
	if !window.open(now.UnixMilli()) {
		return p.unexpected(ctx, repo, "Backup object deletion refused outside a maintenance window")
	}
	if kind == "snapshots" && info.ModTime().After(now.AddDate(0, 0, -p.config.MinKeepDays)) {
		return p.unexpected(ctx, repo, "Backup snapshot deletion refused before the minimum retention age")
	}
	if !window.allowed {
		if window.held {
			return forbiddenStorage
		}
		if window.deletedBytes+size > max(window.startBytes/2, minimumBrakeBytes) {
			return p.brake(ctx, st, repo, window.command)
		}
	}
	dst := filepath.Join("restic-trash", repo.server, now.UTC().Format("2006-01-02"), kind, name)
	if err := root.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	trashDelta, err := moveToTrash(root, src, dst, info)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st.used = max(0, st.used-size)
	st.trash = max(0, st.trash+trashDelta)
	if st.window.command == window.command {
		st.window.deletedBytes += size
	}
	st.change()
	return nil
}

func moveToTrash(root *os.Root, src, dst string, info os.FileInfo) (int64, error) {
	delta := info.Size()
	if old, err := root.Lstat(dst); err == nil {
		if !old.Mode().IsRegular() {
			return 0, forbiddenStorage
		}
		if !info.ModTime().Before(old.ModTime()) {
			return 0, root.Remove(src)
		}
		delta -= old.Size()
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if err := root.Rename(src, dst); err != nil {
		return 0, err
	}
	return delta, nil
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
