package backups

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

// targetPlan is one server's switch: its active repository is frozen and next becomes active.
type targetPlan struct {
	old   policyRecord
	next  policyRepo
	reuse bool
}

// applyTargets applies approved changes whose time has come (S14-TGT-5).
func (s *Service) applyTargets(ctx context.Context) error {
	due, err := dueTargets(ctx, s.db.Reader(), s.clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	var result error
	for _, target := range due {
		if err := s.applyTarget(ctx, target); err != nil {
			result = errors.Join(result, fmt.Errorf("apply backup target %s: %w", target.ID, err))
		}
	}
	return result
}

// refuseHubTarget cancels an approved change to hub storage once hub storage is off for the workspace (S14-HST-2).
func (s *Service) refuseHubTarget(ctx context.Context, target Target, refused bool) error {
	if !refused {
		return nil
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if allowed, err := hubStorageAllowed(ctx, tx, target.WorkspaceID); err != nil || allowed {
			return err
		}
		cancelled, err := cancelTarget(ctx, tx, target.ID, "system", tx.Now().UnixMilli())
		if err != nil {
			return err
		}
		if err := s.notifyTarget(ctx, tx, cancelled, "backup_target_cancelled",
			"The change to hub storage was cancelled: "+ErrHubStorageOff.Error()); err != nil {
			return err
		}
		return auditTarget(ctx, tx, cancelled, "backup_target.cancel", "system")
	})
}

func (s *Service) applyTarget(ctx context.Context, target Target) error {
	if target.Kind == "hub" {
		if allowed, err := hubStorageAllowed(ctx, s.db.Reader(), target.WorkspaceID); err != nil || !allowed {
			return errors.Join(err, s.refuseHubTarget(ctx, target, err == nil))
		}
	}
	if busy, err := workspaceBackupsBusy(ctx, s.db.Reader(), target.WorkspaceID); err != nil || busy {
		return err
	}
	repos, err := activeWorkspaceRepos(ctx, s.db.Reader(), target.WorkspaceID)
	if err != nil {
		return err
	}
	plans := make([]targetPlan, 0, len(repos))
	for _, old := range repos {
		plan, err := s.planTarget(ctx, target, old)
		if err != nil {
			return err
		}
		plans = append(plans, plan)
	}
	applied := false
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		// The copies ran outside this write: a repository created, maintenance started or a change cancelled
		// meanwhile leaves the change for the next run, which plans again. Nothing is written before these checks.
		current, err := activeWorkspaceRepos(ctx, tx, target.WorkspaceID)
		if err != nil || !samePlan(current, plans) {
			return err
		}
		for _, record := range current {
			if blocked, err := s.maintenanceActive(ctx, tx, maintenanceTarget{
				repo: record.repo, window: record.window, command: record.command,
			}); err != nil || blocked {
				return err
			}
		}
		if busy, err := workspaceBackupsBusy(ctx, tx, target.WorkspaceID); err != nil || busy {
			return err
		}
		// A hub admin may have turned hub storage off during the copies: the next run cancels the change.
		if target.Kind == "hub" {
			if allowed, err := hubStorageAllowed(ctx, tx, target.WorkspaceID); err != nil || !allowed {
				return err
			}
		}
		ok, err := activateTarget(ctx, tx, target.ID, tx.Now().UnixMilli())
		if err != nil || !ok {
			return err
		}
		for _, plan := range plans {
			if err := switchRepository(ctx, tx, plan); err != nil {
				return err
			}
			if err := s.policy.alerts.ResolveAll(ctx, tx, "backup_repo", plan.old.repo.id, "storage target changed"); err != nil {
				return err
			}
		}
		applied = true
		if err := s.notifyTarget(ctx, tx, target, "backup_target_applied", "New dumps now go to "+targetName(target)); err != nil {
			return err
		}
		return auditTarget(ctx, tx, target, "backup_target.apply", "system")
	})
	if err != nil || !applied {
		return err
	}
	stamp := s.clock.Now().UnixMilli()
	s.policy.mu.Lock()
	defer s.policy.mu.Unlock()
	for _, plan := range plans {
		if st := s.policy.repos[plan.old.repo.id]; st != nil && st.window.command != "" {
			st.window.closeMS = &stamp
		}
	}
	return nil
}

func samePlan(repos []policyRecord, plans []targetPlan) bool {
	if len(repos) != len(plans) {
		return false
	}
	for i, repo := range repos {
		if repo.repo.id != plans[i].old.repo.id {
			return false
		}
	}
	return true
}

// planTarget finds or seeds a server's repository on the new target: the frozen hub repository when there is one,
// else a new repository holding a copy of the old one's config and keys.
func (s *Service) planTarget(ctx context.Context, target Target, old policyRecord) (targetPlan, error) {
	plan := targetPlan{old: old}
	if target.Kind == "hub" {
		frozen, err := frozenHubRepo(ctx, s.db.Reader(), old.repo.server)
		if err == nil {
			plan.next, plan.reuse = frozen.repo, true
			return plan, nil
		}
		if !errors.Is(err, db.ErrNotFound) {
			return plan, err
		}
	}
	plan.next = policyRepo{id: seedID(target.ID, old.repo.server), workspace: old.repo.workspace, server: old.repo.server, name: old.repo.name, slug: old.repo.slug}
	switch {
	case target.Kind == "bucket":
		plan.next.place = repoPlace{storage: "bucket", target: target.ID, location: plan.next.id}
	case s.hub != nil:
		plan.next.place = repoPlace{storage: "bucket", location: old.repo.server}
	default:
		plan.next.place = repoPlace{storage: "disk", location: "restic/" + old.repo.server}
	}
	from, err := s.objects(ctx, old.repo)
	if err != nil {
		return plan, err
	}
	to, err := s.objects(ctx, plan.next)
	if err != nil {
		return plan, err
	}
	return plan, seedRepository(ctx, from, to)
}

// crockford is the alphabet of the hub's ids.
var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// seedID is the id of the repository a change creates for a server: the same on every run, so a copy that failed
// halfway resumes in the same location instead of leaving one behind.
func seedID(target, server string) string {
	sum := sha256.Sum256([]byte(target + "/" + server))
	return crockford.EncodeToString(sum[:])[:26]
}

// seedRepository copies config and keys: encrypted files, so the server goes on with the same password.
func seedRepository(ctx context.Context, from, to repoObjects) error {
	if err := to.create(ctx); err != nil {
		return err
	}
	refs := []objectRef{{name: "config"}}
	if err := from.list(ctx, "keys", false, func(name string, _ int64) error {
		refs = append(refs, objectRef{"keys", name})
		return nil
	}); err != nil {
		return err
	}
	for _, ref := range refs {
		if err := copyObject(ctx, from, to, ref); err != nil && !notExist(err) {
			return err
		}
	}
	return nil
}

func copyObject(ctx context.Context, from, to repoObjects, ref objectRef) error {
	if _, err := to.stat(ctx, ref); err == nil {
		return nil
	}
	reader, info, err := from.open(ctx, ref, fullEnd)
	if err != nil {
		return err
	}
	defer reader.Close()
	file, err := to.spool(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = to.release(file) }()
	digest, md5 := sha256.New(), s3.NewMD5()
	n, err := io.CopyBuffer(io.MultiWriter(file.file, digest, md5), reader, make([]byte, copyBufferBytes))
	if err != nil {
		return err
	}
	file.size, file.sha256, file.md5 = n, digest.Sum(nil), md5.Sum(nil)
	if file.durable {
		if err := file.file.Sync(); err != nil {
			return err
		}
	}
	if err := to.put(ctx, ref, file, info.received); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return to.release(file)
}
