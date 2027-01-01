package backups

import (
	"context"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type hubBucketRecord struct{ endpoint, bucket, prefix string }

func readHubBucketRecord(ctx context.Context, q db.Querier) (hubBucketRecord, error) {
	var r hubBucketRecord
	err := q.QueryRowContext(ctx, `SELECT endpoint,bucket,prefix FROM backup_hub_bucket WHERE id=1`).Scan(&r.endpoint, &r.bucket, &r.prefix)
	return r, storeError(err)
}

// hubBucketInUse reports a hub repository in the hub bucket, or on its way there.
func hubBucketInUse(ctx context.Context, q db.Querier) (bool, error) {
	var used bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_repos
WHERE target_id IS NULL AND (storage='bucket' OR move_state IS NOT NULL))`).Scan(&used)
	return used, err
}

// hubBucketHolds reports a repository with files in the hub bucket, or on its way there. A server's first request leaves
// the row of a repository without any.
func hubBucketHolds(ctx context.Context, q db.Querier) (bool, error) {
	var holds bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_repos WHERE target_id IS NULL
AND (storage='bucket' AND (initialized_ms IS NOT NULL OR used_bytes>0) OR move_state IS NOT NULL))`).Scan(&holds)
	return holds, err
}

func writeHubBucketRecord(ctx context.Context, tx *db.Tx, configured bool, r hubBucketRecord) error {
	if !configured {
		_, err := tx.ExecContext(ctx, `DELETE FROM backup_hub_bucket`)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO backup_hub_bucket(id,endpoint,bucket,prefix,created_ms) VALUES(1,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET endpoint=excluded.endpoint,bucket=excluded.bucket,prefix=excluded.prefix,created_ms=excluded.created_ms`,
		r.endpoint, r.bucket, r.prefix, tx.Now().UnixMilli())
	return err
}

func policyRecords(ctx context.Context, q db.Querier, where string, args ...any) ([]policyRecord, error) {
	rows, err := q.QueryContext(ctx, policyColumns+" "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []policyRecord
	for rows.Next() {
		r, err := scanPolicyRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func policyRecordByID(ctx context.Context, q db.Querier, id string) (policyRecord, error) {
	return scanPolicyRecord(q.QueryRowContext(ctx, policyColumns+" WHERE r.id=?", id))
}

// reposToRelock lists active hub-bucket repositories whose lock was last extended before cutoff (S14-LCK-3).
func reposToRelock(ctx context.Context, q db.Querier, cutoff int64) ([]policyRepo, error) {
	records, err := policyRecords(ctx, q, `WHERE r.target_id IS NULL AND r.storage='bucket' AND r.archived_ms IS NULL
AND (r.lock_extended_ms IS NULL OR r.lock_extended_ms<=?) ORDER BY r.id`, cutoff)
	repos := make([]policyRepo, 0, len(records))
	for _, record := range records {
		repos = append(repos, record.repo)
	}
	return repos, err
}

func markLockExtended(ctx context.Context, tx *db.Tx, id string, now int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_repos SET lock_extended_ms=?,updated=? WHERE id=?`, now, now, id)
	return err
}

const moveWhere = `WHERE r.target_id IS NULL AND r.storage='disk'`

func countReposToMove(ctx context.Context, q db.Querier) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM backup_repos r `+moveWhere).Scan(&n)
	return n, err
}

// reposToMove lists the hub repositories still on the disk, the one already moving first (S14-MOV-1).
func reposToMove(ctx context.Context, q db.Querier) ([]policyRecord, error) {
	return policyRecords(ctx, q, moveWhere+` ORDER BY r.move_state IS NULL, r.created_ms, r.id`)
}

// movedRepos are the repositories in the hub bucket that came from the disk. A server has one repository in hub storage,
// so none of them has one on the disk again.
func movedRepos(ctx context.Context, q db.Querier) ([]policyRecord, error) {
	return policyRecords(ctx, q, `WHERE r.storage='bucket' AND r.target_id IS NULL AND r.moved_ms IS NOT NULL ORDER BY r.id`)
}

func moveTarget(ctx context.Context, q db.Querier, id string) (maintenanceTarget, error) {
	record, err := policyRecordByID(ctx, q, id)
	return maintenanceTarget{repo: record.repo, window: record.window, command: record.command}, err
}

func beginMove(ctx context.Context, tx *db.Tx, id string, now int64) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE backup_repos SET move_state='copying',move_started_ms=?,updated=?
WHERE id=? AND target_id IS NULL AND storage='disk' AND move_state IS NULL`, now, now, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func moveState(ctx context.Context, q db.Querier, id string) (string, error) {
	var state *string
	err := storeError(q.QueryRowContext(ctx, `SELECT move_state FROM backup_repos WHERE id=?`, id).Scan(&state))
	if err == nil && state == nil {
		return "", errors.New("repository is not moving")
	}
	if err != nil {
		return "", err
	}
	return *state, nil
}

func setMoveState(ctx context.Context, tx *db.Tx, id, state string) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_repos SET move_state=?,updated=? WHERE id=? AND move_state IS NOT NULL`,
		state, tx.Now().UnixMilli(), id)
	return err
}

// endMove switches a verified repository to the hub bucket (S14-MOV-5).
func endMove(ctx context.Context, tx *db.Tx, id string, now int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE backup_repos SET storage='bucket',location=server_id,move_state=NULL,
moved_ms=?,updated=? WHERE id=? AND move_state='verifying'`, now, now, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.Join(err, errors.New("repository is not verifying"))
	}
	return nil
}

// hubStorageAllowed reads whether a workspace may keep dumps in hub storage (S14-HST-1).
func hubStorageAllowed(ctx context.Context, q db.Querier, workspace string) (bool, error) {
	var allowed bool
	err := q.QueryRowContext(ctx, `SELECT allow_hub_storage FROM workspaces WHERE id=?`, workspace).Scan(&allowed)
	return allowed, storeError(err)
}

// hubStorageRefused says whether a workspace's new dumps would go to hub storage while it is off for the workspace:
// no own bucket is current (S14-HST-2).
func hubStorageRefused(ctx context.Context, q db.Querier, workspace string) (bool, error) {
	var refused bool
	err := q.QueryRowContext(ctx, `SELECT NOT w.allow_hub_storage AND NOT EXISTS(SELECT 1 FROM backup_targets t
WHERE t.workspace_id=w.id AND t.state='active' AND t.kind<>'hub') FROM workspaces w WHERE w.id=?`, workspace).Scan(&refused)
	return refused, storeError(err)
}

const targetColumns = `SELECT t.id,t.workspace_id,t.kind,t.name,t.endpoint,t.region,t.bucket,t.prefix,t.path_style,t.access_key_id,
t.versioning,t.state,coalesce(p.name,t.proposed_by),t.proposed_by,t.proposed_ms,coalesce(a.name,t.approved_by),t.approved_ms,
t.effective_ms,t.applied_ms,t.apply_error,t.apply_error_ms,
t.host,t.port,t.username,t.path,t.auth,t.host_key,t.public_key,t.free_bytes,t.total_bytes,t.space_ms,t.secret_key
FROM backup_targets t LEFT JOIN users p ON p.id=t.proposed_by LEFT JOIN users a ON a.id=t.approved_by`

func scanTarget(row interface{ Scan(...any) error }) (Target, *string, error) {
	var t Target
	var secret *string
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.Kind, &t.Name, &t.Endpoint, &t.Region, &t.Bucket, &t.Prefix, &t.PathStyle,
		&t.AccessKeyID, &t.Versioning, &t.State, &t.ProposedBy, &t.ProposedByID, &t.ProposedMS, &t.ApprovedBy, &t.ApprovedMS,
		&t.EffectiveMS, &t.AppliedMS, &t.ApplyError, &t.ApplyErrorMS, &t.Host, &t.Port, &t.Username, &t.Path, &t.Auth,
		&t.HostKey, &t.PublicKey, &t.FreeBytes, &t.TotalBytes, &t.SpaceMS, &secret)
	t.HostFingerprint = hostFingerprint(t.HostKey)
	return t, secret, storeError(err)
}

func targetsWhere(ctx context.Context, q db.Querier, where string, args ...any) ([]Target, error) {
	rows, err := q.QueryContext(ctx, targetColumns+" "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Target
	for rows.Next() {
		t, _, err := scanTarget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func workspaceTargets(ctx context.Context, q db.Querier, workspace string) ([]Target, error) {
	return targetsWhere(ctx, q, `WHERE t.workspace_id=? AND t.state IN ('active','proposed','approved') ORDER BY t.id`, workspace)
}

func targetWithSecret(ctx context.Context, q db.Querier, id string) (Target, *string, error) {
	return scanTarget(q.QueryRowContext(ctx, targetColumns+" WHERE t.id=?", id))
}

func readTarget(ctx context.Context, q db.Querier, id string) (Target, error) {
	t, _, err := targetWithSecret(ctx, q, id)
	return t, err
}

func insertTarget(ctx context.Context, tx *db.Tx, t Target, secret *string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO backup_targets(id,workspace_id,kind,name,endpoint,region,bucket,prefix,path_style,
access_key_id,secret_key,versioning,host,port,username,path,auth,host_key,public_key,free_bytes,total_bytes,space_ms,
state,proposed_by,proposed_ms,updated) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'proposed',?,?,?)`,
		t.ID, t.WorkspaceID, t.Kind, t.Name, t.Endpoint, t.Region, t.Bucket, t.Prefix, t.PathStyle, t.AccessKeyID, secret,
		t.Versioning, t.Host, t.Port, t.Username, t.Path, t.Auth, t.HostKey, t.PublicKey, t.FreeBytes, t.TotalBytes, t.SpaceMS,
		t.ProposedBy, t.ProposedMS, t.ProposedMS)
	return err
}

// proposerStands tells whether who proposed a change may still do so: an enabled member who manages backups.
func proposerStands(ctx context.Context, q db.Querier, target string) (bool, error) {
	var stands bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_targets t JOIN users u ON u.id=t.proposed_by
JOIN workspace_members m ON m.user_id=u.id AND m.workspace_id=t.workspace_id WHERE t.id=? AND u.disabled=0 AND (
    m.role='owner' OR m.role='developer' AND EXISTS(
    SELECT 1 FROM json_each(m.permissions) WHERE value='backups.manage')))`, target).Scan(&stands)
	return stands, err
}

func approveTarget(ctx context.Context, tx *db.Tx, id, user, versioning string, now, effective int64) (Target, error) {
	res, err := tx.ExecContext(ctx, `UPDATE backup_targets SET state='approved',approved_by=?,approved_ms=?,effective_ms=?,
versioning=?,updated=? WHERE id=? AND state='proposed'`, user, now, effective, versioning, now, id)
	if err := changed(res, err); err != nil {
		return Target{}, err
	}
	return readTarget(ctx, tx, id)
}

func cancelTarget(ctx context.Context, tx *db.Tx, id, user string, now int64) (Target, error) {
	res, err := tx.ExecContext(ctx, `UPDATE backup_targets SET state='cancelled',cancelled_by=?,cancelled_ms=?,
secret_key=NULL,apply_error='',apply_error_ms=NULL,updated=? WHERE id=? AND state IN ('proposed','approved')`, user, now, now, id)
	if err := changed(res, err); err != nil {
		return Target{}, err
	}
	target, err := readTarget(ctx, tx, id)
	if err != nil {
		return Target{}, err
	}
	return target, forgetUnreadable(ctx, tx, target.WorkspaceID)
}

// setApplyError records why an approved change could not be applied, and reports its first failure (S14-TGT-12).
func setApplyError(ctx context.Context, tx *db.Tx, id, class string, now int64) (bool, error) {
	var last string
	err := storeError(tx.QueryRowContext(ctx, `SELECT apply_error FROM backup_targets WHERE id=? AND state='approved'`, id).Scan(&last))
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE backup_targets SET apply_error=?,apply_error_ms=?,updated=? WHERE id=?`, class, now, now, id)
	return last == "", err
}

// repoTimes maps repository ids to times.
type repoTimes map[string]int64

// holds reports that every repository a plan gives up is still marked unreadable.
func (r repoTimes) holds(plans []targetPlan) bool {
	for _, plan := range plans {
		if _, ok := r[plan.old.repo.id]; plan.empty && !ok {
			return false
		}
	}
	return true
}

// unreadableRepos says since when a workspace's active repositories could not be read by the change that waits to
// apply (S14-TGT-13).
func unreadableRepos(ctx context.Context, q db.Querier, workspace string) (repoTimes, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,unreadable_since_ms FROM backup_repos
WHERE workspace_id=? AND archived_ms IS NULL AND unreadable_since_ms IS NOT NULL`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := repoTimes{}
	for rows.Next() {
		var id string
		var since int64
		if err := rows.Scan(&id, &since); err != nil {
			return nil, err
		}
		out[id] = since
	}
	return out, rows.Err()
}

func columnStrings(ctx context.Context, q db.Querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

// markUnreadable starts the time of repositories a try could not read and forgets it for those it could.
func markUnreadable(ctx context.Context, tx *db.Tx, started, readable []string, now int64) error {
	for _, id := range started {
		if _, err := tx.ExecContext(ctx, `UPDATE backup_repos SET unreadable_since_ms=?,updated=?
WHERE id=? AND archived_ms IS NULL AND unreadable_since_ms IS NULL`, now, now, id); err != nil {
			return err
		}
	}
	for _, id := range readable {
		if _, err := tx.ExecContext(ctx, `UPDATE backup_repos SET unreadable_since_ms=NULL,updated=? WHERE id=?`, now, id); err != nil {
			return err
		}
	}
	return nil
}

func forgetUnreadable(ctx context.Context, tx *db.Tx, workspace string) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_repos SET unreadable_since_ms=NULL,updated=?
WHERE workspace_id=? AND unreadable_since_ms IS NOT NULL`, tx.Now().UnixMilli(), workspace)
	return err
}

// setupServers names the servers whose repository started empty and waits for "backup setup" (S14-TGT-13).
func setupServers(ctx context.Context, q db.Querier, workspace string) ([]string, error) {
	return columnStrings(ctx, q, `SELECT v.name FROM backup_repos r JOIN servers v ON v.id=r.server_id
WHERE r.workspace_id=? AND r.archived_ms IS NULL AND r.setup_again=1 AND r.initialized_ms IS NULL ORDER BY v.name,v.id`, workspace)
}

// targetsAtPlace are a workspace's current and retired targets in the same place as t that hold a secret: the same
// bucket and prefix, or the same server, user and path.
func targetsAtPlace(ctx context.Context, q db.Querier, t Target) ([]Target, error) {
	return targetsWhere(ctx, q, `WHERE t.workspace_id=? AND t.kind=? AND t.endpoint=? AND t.region=? AND t.bucket=?
AND t.prefix=? AND t.host=? AND t.port=? AND t.username=? AND t.path=? AND t.state IN ('active','retired') AND t.secret_key IS NOT NULL ORDER BY t.id`,
		t.WorkspaceID, t.Kind, t.Endpoint, t.Region, t.Bucket, t.Prefix, t.Host, t.Port, t.Username, t.Path)
}

func writeTargetVersioning(ctx context.Context, tx *db.Tx, id, versioning string) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_targets SET versioning=?,updated=? WHERE id=?`, versioning, tx.Now().UnixMilli(), id)
	return err
}

func writeTargetKey(ctx context.Context, tx *db.Tx, id, accessKeyID, secret, versioning string) error {
	res, err := tx.ExecContext(ctx, `UPDATE backup_targets SET access_key_id=?,secret_key=?,versioning=?,updated=?
WHERE id=? AND state IN ('active','retired')`, accessKeyID, secret, versioning, tx.Now().UnixMilli(), id)
	return changed(res, err)
}

func changed(res interface{ RowsAffected() (int64, error) }, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrInvalidState
	}
	return err
}

func pendingTargets(ctx context.Context, q db.Querier) ([]PendingTarget, error) {
	targets, err := targetsWhere(ctx, q, `WHERE t.state IN ('proposed','approved') ORDER BY t.proposed_ms,t.id`)
	if err != nil {
		return nil, err
	}
	out := make([]PendingTarget, 0, len(targets))
	for _, t := range targets {
		ws, err := workspaceLabel(ctx, q, t.WorkspaceID)
		if err != nil {
			return nil, err
		}
		out = append(out, PendingTarget{Target: t, WorkspaceSlug: ws.slug, WorkspaceName: ws.name})
	}
	return out, nil
}

type workspaceNames struct{ name, slug string }

func workspaceLabel(ctx context.Context, q db.Querier, id string) (workspaceNames, error) {
	var w workspaceNames
	err := q.QueryRowContext(ctx, `SELECT name,slug FROM workspaces WHERE id=?`, id).Scan(&w.name, &w.slug)
	return w, storeError(err)
}

// dueTargets lists the changes to apply, those that failed before last: they may take long to fail again.
func dueTargets(ctx context.Context, q db.Querier, now int64) ([]Target, error) {
	return targetsWhere(ctx, q, `JOIN workspaces w ON w.id=t.workspace_id
WHERE t.state='approved' AND t.effective_ms<=? AND w.status='active' ORDER BY t.apply_error<>'',t.effective_ms,t.id`, now)
}

// workspaceBackupsBusy reports a queued or running backup run, or an open maintenance window, in a workspace.
func workspaceBackupsBusy(ctx context.Context, q db.Querier, workspace string) (bool, error) {
	var busy bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_runs r JOIN backup_jobs j ON j.id=r.job_id
JOIN backup_sources s ON s.id=j.source_id JOIN servers v ON v.id=s.server_id
WHERE v.workspace_id=? AND r.status IN ('queued','running'))`, workspace).Scan(&busy)
	return busy, err
}

func activeWorkspaceRepos(ctx context.Context, q db.Querier, workspace string) ([]policyRecord, error) {
	return policyRecords(ctx, q, `WHERE r.workspace_id=? AND r.archived_ms IS NULL ORDER BY r.id`, workspace)
}

func frozenHubRepo(ctx context.Context, q db.Querier, server string) (policyRecord, error) {
	return scanPolicyRecord(q.QueryRowContext(ctx, policyColumns+` WHERE r.server_id=? AND r.target_id IS NULL
AND r.archived_reason='target_changed'`, server))
}

// switchRepository freezes a server's active repository and makes the next one active (S14-TGT-5).
func switchRepository(ctx context.Context, tx *db.Tx, plan targetPlan) error {
	now := tx.Now().UnixMilli()
	res, err := tx.ExecContext(ctx, `UPDATE backup_repos SET archived_ms=?,archived_reason='target_changed',unreadable_since_ms=NULL,updated=?,
window_close_ms=CASE WHEN window_open_ms IS NOT NULL THEN min(?,coalesce(window_close_ms,?)) END
WHERE id=? AND archived_ms IS NULL`, now, now, now, now, plan.old.repo.id)
	if err := changed(res, err); err != nil {
		return err
	}
	if plan.reuse {
		// A purge begun since the copy keeps it frozen: the write fails and the next run plans again.
		return changed(tx.ExecContext(ctx, `UPDATE backup_repos SET archived_ms=NULL,archived_reason=NULL,updated=?,
initialized_ms=CASE WHEN ? THEN NULL ELSE coalesce(initialized_ms,(SELECT o.initialized_ms FROM backup_repos o WHERE o.id=?)) END,
setup_again=(? OR setup_again) WHERE id=? AND archived_reason='target_changed' AND purge_started_ms IS NULL`,
			now, plan.empty, plan.old.repo.id, plan.empty, plan.next.id))
	}
	var target any
	if plan.next.place.target != "" {
		target = plan.next.place.target
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO backup_repos(id,workspace_id,server_id,server_name,target_id,storage,location,
restic_version,created_ms,initialized_ms,password_confirmed_ms,setup_again,updated)
SELECT ?,workspace_id,server_id,server_name,?,?,?,restic_version,?,CASE WHEN ? THEN NULL ELSE initialized_ms END,
password_confirmed_ms,? OR setup_again,? FROM backup_repos WHERE id=?`,
		plan.next.id, target, plan.next.place.storage, plan.next.place.location, now, plan.empty, plan.empty, now, plan.old.repo.id)
	return err
}

// activateTarget makes an approved change current and retires the target it replaces.
func activateTarget(ctx context.Context, tx *db.Tx, id string, now int64) (bool, error) {
	var workspace string
	err := storeError(tx.QueryRowContext(ctx, `SELECT workspace_id FROM backup_targets WHERE id=? AND state='approved'`, id).Scan(&workspace))
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE backup_targets SET state='retired',retired_ms=?,updated=?
WHERE workspace_id=? AND state='active'`, now, now, workspace); err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE backup_targets SET state='active',applied_ms=?,apply_error='',apply_error_ms=NULL,updated=? WHERE id=?`, now, now, id)
	return err == nil, err
}

// forgetTargetSecrets drops a purged workspace's bucket keys and cancels its pending change (S14-TGT-8).
func forgetTargetSecrets(ctx context.Context, tx *db.Tx, workspace string) error {
	now := tx.Now().UnixMilli()
	if err := deleteSSHKey(ctx, tx, workspace); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE backup_targets SET state='cancelled',cancelled_ms=?,apply_error='',
apply_error_ms=NULL,updated=? WHERE workspace_id=? AND state IN ('proposed','approved')`, now, now, workspace); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE backup_targets SET secret_key=NULL,updated=? WHERE workspace_id=? AND secret_key IS NOT NULL`,
		now, workspace)
	return err
}
