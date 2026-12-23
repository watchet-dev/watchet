package backups

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

const (
	// targetApplyLimit bounds one workspace's change in a run, so a slow storage leaves time for the others.
	targetApplyLimit = 5 * time.Minute
	// seedStepLimit bounds one listing or one copied file: a key file is a few hundred bytes.
	seedStepLimit = time.Minute
	// unreadableLimit is how long an old repository stays unreadable before its server starts an empty one.
	unreadableLimit = 24 * time.Hour
)

// targetPlan is one server's switch: its active repository is frozen and next becomes active.
type targetPlan struct {
	old   policyRecord
	next  policyRepo
	reuse bool
	// empty: the old repository is gone, so next starts without its keys (S14-TGT-13).
	empty bool
	// asked: the old repository was tried, or its storage is already known to be unreachable.
	asked bool
}

// applyTargets applies approved changes whose time has come (S14-TGT-5). A change that fails keeps its error and
// leaves the others to go on (S14-TGT-12).
func (s *Service) applyTargets(ctx context.Context) error {
	due, err := dueTargets(ctx, s.db.Reader(), s.clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	var result error
	for _, target := range due {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		err := s.applyTarget(ctx, target)
		if err == nil {
			continue
		}
		result = errors.Join(result, fmt.Errorf("apply backup target %s: %w", target.ID, err))
		if ctx.Err() == nil {
			result = errors.Join(result, s.recordApplyFailure(ctx, target, err))
		}
	}
	return result
}

// recordApplyFailure stores the class of a failed apply; the first one of a change alerts its workspace
// (S14-TGT-12).
func (s *Service) recordApplyFailure(ctx context.Context, target Target, failure error) error {
	class := applyErrorClass(failure)
	return s.db.Write(ctx, func(tx *db.Tx) error {
		first, err := setApplyError(ctx, tx, target.ID, class, tx.Now().UnixMilli())
		if err != nil || !first {
			return err
		}
		return s.notifyTarget(ctx, tx, target, targetFailedAlert,
			fmt.Sprintf("The change to %s could not be applied: %s", targetName(target), applyErrorTexts[class]))
	})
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
	plans, err := s.planTargets(ctx, target, repos)
	if err != nil {
		return err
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
		// A key replaced during the copies made the old storage readable: the next run copies from it.
		if stillUnreadable, err := unreadableRepos(ctx, tx, target.WorkspaceID); err != nil || !stillUnreadable.holds(plans) {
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
		if err := errors.Join(deleteUsedSSHKey(ctx, tx, target.WorkspaceID, target.PublicKey), s.alertTargetSpace(ctx, tx, target)); err != nil {
			return err
		}
		applied = true
		notice, err := appliedNotice(ctx, tx, target)
		if err != nil {
			return err
		}
		if err := s.notifyTarget(ctx, tx, target, "backup_target_applied", notice); err != nil {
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

// appliedNotice tells where new dumps go and which servers need setup again; their names come last, where a cut of
// a long text takes only names.
func appliedNotice(ctx context.Context, tx *db.Tx, target Target) (string, error) {
	notice := "New dumps now go to " + targetName(target)
	servers, err := setupServers(ctx, tx, target.WorkspaceID)
	if err != nil || len(servers) == 0 {
		return notice, err
	}
	return notice + `. The old repositories of some servers could not be read; run "sudo watchet-agent backup setup" again on: ` +
		strings.Join(servers, ", "), nil
}

// planTargets plans every server's switch. It goes on past a server whose old repository cannot be read, so each
// server's time without a readable one is kept (S14-TGT-13), and stops at the first error of the new storage.
func (s *Service) planTargets(ctx context.Context, target Target, repos []policyRecord) ([]targetPlan, error) {
	since, err := unreadableRepos(ctx, s.db.Reader(), target.WorkspaceID)
	if err != nil {
		return nil, err
	}
	work, cancel := context.WithTimeout(ctx, targetApplyLimit)
	defer cancel()
	now := s.clock.Now().UnixMilli()
	plans := make([]targetPlan, 0, len(repos))
	unreachable := map[repoPlace]*storageError{}
	var started, readable []string
	var failure, waiting error
	for _, old := range repos {
		id := old.repo.id
		storage := repoPlace{storage: old.repo.place.storage, target: old.repo.place.target}
		plan, oldErr, err := s.planTarget(work, target, old, unreachable[storage])
		if work.Err() != nil {
			failure = errors.Join(errors.New("the change took too long"), work.Err())
			break
		}
		from, marked := since[id]
		switch {
		case !plan.asked:
			// The new storage or the hub failed first: nothing is known of the old one, and its wait goes on.
		case oldErr == nil || !oldErr.unreadable():
			if marked {
				readable = append(readable, id)
			}
		case err != nil:
			// With the new storage failing too, nothing says that the old one is gone.
		default:
			if oldErr.connection() {
				unreachable[storage] = oldErr
			}
			if !marked {
				from, started = now, append(started, id)
			}
			if target.EffectiveMS != nil && now-max(from, *target.EffectiveMS) >= unreadableLimit.Milliseconds() {
				oldErr = nil
				plan.empty, err = s.startEmpty(work, plan.next)
			}
		}
		if err != nil {
			failure = err
			break
		}
		if oldErr != nil {
			if waiting == nil {
				waiting = oldErr
			}
			continue
		}
		plans = append(plans, plan)
	}
	if failure == nil {
		failure = waiting
	}
	if len(started)+len(readable) != 0 && ctx.Err() == nil {
		failure = errors.Join(failure, s.db.Write(ctx, func(tx *db.Tx) error {
			return markUnreadable(ctx, tx, started, readable, now)
		}))
	}
	return plans, failure
}

// planTarget seeds a server's repository on the new target with the old one's config and keys: the frozen hub
// repository when there is one, else a new repository. oldErr is what reading the old repository
// failed with; the new storage is then checked too, and err is its error. A storage known to be unreachable is not
// tried again for each of its servers.
func (s *Service) planTarget(ctx context.Context, target Target, old policyRecord, unreachable *storageError) (plan targetPlan, oldErr *storageError, err error) {
	plan = targetPlan{old: old}
	var frozen policyRecord
	if target.Kind == "hub" {
		frozen, err = frozenHubRepo(ctx, s.db.Reader(), old.repo.server)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return plan, nil, err
		}
		plan.reuse = err == nil
	}
	plan.next = policyRepo{id: seedID(target.ID, old.repo.server), workspace: old.repo.workspace, server: old.repo.server, name: old.repo.name, slug: old.repo.slug}
	switch {
	case plan.reuse:
		plan.next = frozen.repo
	case target.Kind != "hub":
		plan.next.place = repoPlace{storage: "bucket", target: target.ID, location: plan.next.id, sftp: target.Kind == kindSFTP}
	case s.hub != nil:
		plan.next.place = repoPlace{storage: "bucket", location: old.repo.server}
	default:
		plan.next.place = repoPlace{storage: "disk", location: "restic/" + old.repo.server}
	}
	to, err := s.objects(ctx, plan.next)
	if err != nil {
		return plan, nil, newStorage(err)
	}
	if plan.reuse {
		if err := checkFrozen(ctx, to, frozen); err != nil {
			return plan, nil, newStorage(err)
		}
	}
	plan.asked = true
	if unreachable != nil {
		err = unreachable
	} else if from, openErr := s.objects(ctx, old.repo); openErr != nil {
		err = oldStorage(openErr)
	} else {
		err = seedRepository(ctx, from, to, old.initialized)
	}
	var failed *storageError
	if !errors.As(err, &failed) || !failed.old {
		return plan, nil, err
	}
	_, err = seedStep(ctx, func(ctx context.Context) (objectInfo, error) { return to.stat(ctx, objectRef{name: "config"}) })
	if err != nil && !notExist(err) {
		return plan, failed, newStorage(err)
	}
	return plan, failed, nil
}

// checkFrozen refuses a frozen repository that holds dumps but cannot be opened again: its config is gone, or a purge
// began to delete its files.
func checkFrozen(ctx context.Context, objects repoObjects, frozen policyRecord) error {
	if frozen.purging {
		return errRepositoryMissing
	}
	if !frozen.initialized {
		return nil
	}
	_, err := seedStep(ctx, func(ctx context.Context) (objectInfo, error) { return objects.stat(ctx, objectRef{name: "config"}) })
	if notExist(err) {
		return errRepositoryMissing
	}
	return err
}

// startEmpty readies the new repository of a server whose old one is gone, and reports whether it starts empty. A
// complete copy an earlier try made is used as it is; keys copied without the config are removed, because restic
// initializes no repository that holds keys.
func (s *Service) startEmpty(ctx context.Context, next policyRepo) (bool, error) {
	to, err := s.objects(ctx, next)
	if err != nil {
		return false, newStorage(err)
	}
	if _, err := to.stat(ctx, objectRef{name: "config"}); err == nil {
		return false, nil
	} else if !notExist(err) {
		return false, newStorage(err)
	}
	keys, err := repositoryKeys(ctx, to)
	if err != nil {
		return false, newStorage(err)
	}
	for _, ref := range keys {
		info, err := to.stat(ctx, ref)
		if err == nil {
			_, err = to.trash(ctx, ref, info, s.clock.Now())
		}
		if err != nil && !notExist(err) {
			return false, newStorage(err)
		}
	}
	return true, nil
}

// crockford is the alphabet of the hub's ids.
var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// seedID is the id of the repository a change creates for a server: the same on every run, so a copy that failed
// halfway resumes in the same location instead of leaving one behind.
func seedID(target, server string) string {
	sum := sha256.Sum256([]byte(target + "/" + server))
	return crockford.EncodeToString(sum[:])[:26]
}

// seedStep bounds one request or copy, so a storage that never answers counts as unreachable.
func seedStep[T any](ctx context.Context, step func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, seedStepLimit)
	defer cancel()
	return step(ctx)
}

// repositoryKeys lists a repository's key files; a disk repository that was never created has none.
func repositoryKeys(ctx context.Context, objects repoObjects) ([]objectRef, error) {
	return seedStep(ctx, func(ctx context.Context) ([]objectRef, error) {
		var keys []objectRef
		err := objects.list(ctx, "keys", false, func(name string, _ int64) error {
			keys = append(keys, objectRef{"keys", name})
			return nil
		})
		if notExist(err) {
			return nil, nil
		}
		return keys, err
	})
}

// seedRepository copies config and keys: encrypted files, so the server goes on with the same password. The config
// goes last: a repository on the new storage that has one is a complete copy. An initialized repository without its
// config or keys lost them; only one that nobody initialized has none to copy (S14-TGT-13). A repository on the new
// storage with another config is another repository, and keeps its own keys.
func seedRepository(ctx context.Context, from, to repoObjects, initialized bool) error {
	refs, err := repositoryKeys(ctx, from)
	if err != nil {
		return oldStorage(err)
	}
	config := objectRef{name: "config"}
	_, err = seedStep(ctx, func(ctx context.Context) (objectInfo, error) { return from.stat(ctx, config) })
	switch {
	case err != nil && !notExist(err):
		return oldStorage(err)
	case initialized && (err != nil || len(refs) == 0):
		return oldStorage(errRepositoryMissing)
	}
	if err := to.create(ctx); err != nil {
		return newStorage(err)
	}
	if other, err := otherRepository(ctx, from, to); err != nil || other {
		return err
	}
	for _, ref := range append(refs, config) {
		_, err := seedStep(ctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, copyObject(ctx, from, to, ref) })
		if notExist(err) {
			if !initialized {
				continue
			}
			err = oldStorage(errRepositoryMissing)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// otherRepository reports that both storages have a config and the two differ.
func otherRepository(ctx context.Context, from, to repoObjects) (bool, error) {
	there, err := readConfig(ctx, to)
	if notExist(err) {
		return false, nil
	}
	if err != nil {
		return false, newStorage(err)
	}
	here, err := readConfig(ctx, from)
	if notExist(err) {
		return true, nil
	}
	if err != nil {
		return false, oldStorage(err)
	}
	return !bytes.Equal(there, here), nil
}

// maxConfigBytes is far above restic's config file, a few hundred bytes.
const maxConfigBytes = 1 << 20

func readConfig(ctx context.Context, objects repoObjects) ([]byte, error) {
	return seedStep(ctx, func(ctx context.Context) ([]byte, error) {
		reader, _, err := objects.open(ctx, objectRef{name: "config"}, fullEnd)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(io.LimitReader(reader, maxConfigBytes))
	})
}

// oldReader keeps the error of reading the old storage apart from those of writing the copy.
type oldReader struct {
	io.Reader
	err error
}

func (r *oldReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}

// copyObject copies one file unless the new storage has it; a file the old storage lacks is os.ErrNotExist.
func copyObject(ctx context.Context, from, to repoObjects, ref objectRef) error {
	if _, err := to.stat(ctx, ref); err == nil {
		return nil
	} else if !notExist(err) {
		return newStorage(err)
	}
	reader, info, err := from.open(ctx, ref, fullEnd)
	if notExist(err) {
		return os.ErrNotExist
	}
	if err != nil {
		return oldStorage(err)
	}
	defer reader.Close()
	file, err := to.spool(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = to.release(file) }()
	digest, md5, source := sha256.New(), s3.NewMD5(), &oldReader{Reader: reader}
	n, err := io.CopyBuffer(io.MultiWriter(file.file, digest, md5), source, make([]byte, copyBufferBytes))
	if source.err != nil {
		return oldStorage(source.err)
	}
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
		return newStorage(err)
	}
	return to.release(file)
}
