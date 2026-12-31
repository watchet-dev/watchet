// Package errtrack stores and processes Sentry-compatible error reports.
package errtrack

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

const (
	projectTable  = "error_projects"
	hashKeyColumn = "user_hash_key"
	// QuotaColumn names the workspace quota for live error projects.
	QuotaColumn = "error_projects"
)

// RegisterSecrets registers the per-project user hash key for key checks and rotation.
func RegisterSecrets(keys *secrets.Keyring) error {
	return keys.RegisterField(projectTable, hashKeyColumn)
}

type projectScope struct {
	workspace string
	project   string
}

type projectRow struct {
	id, workspace, name, platform                                                      string
	intID                                                                              int64
	publicKey, userHashKey                                                             string
	allowedOrigins, alertEnvs                                                          []string
	rateLimit, retentionDays, budgetMiB, maxIssues                                     int
	paused, scrubEnabled, keepEmail, keepExtra, alertIncludeMessage                    bool
	ipMode, minAlertLevel                                                              string
	mutedUntil, deleted, lastEvent                                                     *int64
	storedBytes, droppedRate, droppedSize, droppedInvalid, droppedFlood, droppedBudget int64
	digestWindow, digestCount                                                          int64
	created, updated                                                                   int64
}

const projectColumns = `p.id, p.workspace_id, p.int_id, p.name, p.platform, p.public_key, p.user_hash_key,
	p.allowed_origins, p.rate_limit_per_min, p.retention_d, p.storage_budget_mb, p.max_issues, p.paused,
	p.muted_until_ms, p.scrub_enabled, p.ip_mode, p.keep_email, p.keep_extra, p.alert_include_message,
	p.min_alert_level, p.alert_envs, p.stored_bytes, p.dropped_rate, p.dropped_size, p.dropped_invalid,
	p.dropped_flood, p.dropped_budget, p.digest_window_ms, p.digest_count, p.deleted_ms, p.last_event_ms, p.created, p.updated`

type scanner interface{ Scan(...any) error }

func scanProject(row scanner) (p projectRow, err error) {
	var origins, envs []byte
	err = row.Scan(&p.id, &p.workspace, &p.intID, &p.name, &p.platform, &p.publicKey, &p.userHashKey,
		&origins, &p.rateLimit, &p.retentionDays, &p.budgetMiB, &p.maxIssues, &p.paused, &p.mutedUntil,
		&p.scrubEnabled, &p.ipMode, &p.keepEmail, &p.keepExtra, &p.alertIncludeMessage, &p.minAlertLevel,
		&envs, &p.storedBytes, &p.droppedRate, &p.droppedSize, &p.droppedInvalid, &p.droppedFlood, &p.droppedBudget,
		&p.digestWindow, &p.digestCount, &p.deleted, &p.lastEvent, &p.created, &p.updated)
	if err != nil {
		return p, storeError(err)
	}
	return p, errors.Join(json.Unmarshal(origins, &p.allowedOrigins), json.Unmarshal(envs, &p.alertEnvs))
}

func (p projectRow) scope() projectScope {
	return projectScope{workspace: p.workspace, project: p.id}
}

func ingestProject(ctx context.Context, q db.Querier, intID int64) (projectRow, error) {
	return scanProject(q.QueryRowContext(ctx, `SELECT `+projectColumns+` FROM error_projects p
		JOIN workspaces w ON w.id=p.workspace_id
		WHERE p.int_id=? AND p.deleted_ms IS NULL AND w.status='active'`, intID))
}

func addDrops(ctx context.Context, tx *db.Tx, scope projectScope, d dropCounts) error {
	_, err := tx.ExecContext(ctx, `UPDATE error_projects SET dropped_rate=dropped_rate+?,
		dropped_size=dropped_size+?, dropped_invalid=dropped_invalid+?, dropped_flood=dropped_flood+?,
		dropped_budget=dropped_budget+? WHERE workspace_id=? AND id=? AND deleted_ms IS NULL`,
		d.rate, d.size, d.invalid, d.flood, d.budget, scope.workspace, scope.project)
	return err
}

func readProject(ctx context.Context, q db.Querier, scope projectScope) (projectRow, error) {
	return scanProject(q.QueryRowContext(ctx, `SELECT `+projectColumns+` FROM error_projects p
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL`, scope.workspace, scope.project))
}

func insertProject(ctx context.Context, tx *db.Tx, scope projectScope, intID int64, name, platform, publicKey, hashEnvelope string, rid *string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO error_projects
		(id, workspace_id, int_id, name, platform, public_key, user_hash_key, rid, created, updated)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, scope.project, scope.workspace, intID, name, platform, publicKey, hashEnvelope, rid, now, now)
	return err
}

func projectByRID(ctx context.Context, q db.Querier, workspace, rid string) (id string, err error) {
	err = q.QueryRowContext(ctx, "SELECT id FROM error_projects WHERE workspace_id=? AND rid=? AND deleted_ms IS NULL",
		workspace, rid).Scan(&id)
	return id, storeError(err)
}

type issueRow struct {
	projectID                                                string
	id, fingerprint, title, culprit, level, platform, status string
	groupingVersion                                          int
	firstSeen, lastSeen, lastReceived                        int64
	eventCount, userCount                                    int64
	environments                                             []string
	firstRelease, lastRelease, lastEnv                       string
	resolved, ignoredUntil, ignoreUntilCount, regressed      *int64
	resolvedInRelease                                        *string
	regressionCount, created, updated                        int64
	// pendingAlert is the alert kind still to be sent, "" for none (S4-ALR-7).
	pendingAlert string
}

const issueColumns = `i.project_id, i.id, i.fingerprint, i.grouping_version, i.title, i.culprit, i.level, i.platform,
	i.status, i.first_seen_ms, i.last_seen_ms, i.event_count, i.user_count, i.environments,
	i.first_release, i.last_release, i.last_env, i.resolved_ms, i.resolved_in_release, i.ignored_until_ms,
	i.ignore_until_count, i.last_received_ms, i.regressed_ms, i.regression_count, i.pending_alert, i.created, i.updated`

const scopedIssue = ` FROM error_issues i JOIN error_projects p ON p.id=i.project_id
	WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL AND i.id=?`

func readIssue(ctx context.Context, q db.Querier, scope projectScope, id string) (issueRow, error) {
	return scanIssue(q.QueryRowContext(ctx, `SELECT `+issueColumns+scopedIssue, scope.workspace, scope.project, id))
}

func scanIssue(row scanner) (i issueRow, err error) {
	var envs []byte
	err = row.Scan(
		&i.projectID, &i.id, &i.fingerprint, &i.groupingVersion, &i.title, &i.culprit, &i.level, &i.platform,
		&i.status, &i.firstSeen, &i.lastSeen, &i.eventCount, &i.userCount, &envs, &i.firstRelease,
		&i.lastRelease, &i.lastEnv, &i.resolved, &i.resolvedInRelease, &i.ignoredUntil, &i.ignoreUntilCount,
		&i.lastReceived, &i.regressed, &i.regressionCount, &i.pendingAlert, &i.created, &i.updated)
	if err != nil {
		return i, storeError(err)
	}
	return i, json.Unmarshal(envs, &i.environments)
}

func insertIssue(ctx context.Context, tx *db.Tx, scope projectScope, i issueRow) error {
	now := tx.Now().UnixMilli()
	res, err := tx.ExecContext(ctx, `INSERT INTO error_issues
		(id, project_id, fingerprint, title, culprit, level, platform, first_seen_ms, last_seen_ms,
		first_release, last_release, last_env, last_received_ms, created, updated)
		SELECT ?, p.id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM error_projects p
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL`,
		i.id, i.fingerprint, i.title, i.culprit, i.level, i.platform, i.firstSeen, i.lastSeen,
		i.firstRelease, i.lastRelease, i.lastEnv, i.lastReceived, now, now, scope.workspace, scope.project)
	return requireChange(res, err)
}

type eventRow struct {
	id, level, release, environment, message string
	ts, received                             int64
	data                                     []byte
}

func readEvent(ctx context.Context, q db.Querier, scope projectScope, issueID, eventID string) (e eventRow, err error) {
	err = q.QueryRowContext(ctx, `SELECT e.id, e.level, e.release, e.environment, e.message, e.ts_ms, e.received_ms, e.data
		FROM error_events e JOIN error_issues i ON i.id=e.issue_id AND i.project_id=e.project_id
		JOIN error_projects p ON p.id=i.project_id
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL AND i.id=? AND e.id=?`,
		scope.workspace, scope.project, issueID, eventID).
		Scan(&e.id, &e.level, &e.release, &e.environment, &e.message, &e.ts, &e.received, &e.data)
	return e, storeError(err)
}

func insertEvent(ctx context.Context, tx *db.Tx, scope projectScope, issueID string, e eventRow) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO error_events
		(project_id, id, issue_id, ts_ms, received_ms, level, release, environment, message, size, data)
		SELECT p.id, ?, i.id, ?, ?, ?, ?, ?, ?, ?, ?`+scopedIssue,
		e.id, e.ts, e.received, e.level, e.release, e.environment, e.message, len(e.data), e.data,
		scope.workspace, scope.project, issueID)
	return requireChange(res, err)
}

func rememberEvent(ctx context.Context, tx *db.Tx, scope projectScope, eventID string, received int64) (bool, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO error_event_ids (project_id, event_id, received_ms)
		SELECT id, ?, ? FROM error_projects WHERE workspace_id=? AND id=? AND deleted_ms IS NULL
		ON CONFLICT (project_id, event_id) DO NOTHING`, eventID, received, scope.workspace, scope.project)
	return changed(res, err)
}

func incrementHour(ctx context.Context, tx *db.Tx, scope projectScope, issueID string, hour int64) (int64, error) {
	var count int64
	err := tx.QueryRowContext(ctx, `INSERT INTO error_counts_1h (issue_id, ts, n)
		SELECT i.id, ?, 1`+scopedIssue+`
		ON CONFLICT (issue_id, ts) DO UPDATE SET n=n+1 RETURNING n`,
		hour, scope.workspace, scope.project, issueID).Scan(&count)
	return count, storeError(err)
}

// firstOfDay reports that the issue has no event yet on the UTC day of received; ask before incrementHour.
func firstOfDay(ctx context.Context, tx *db.Tx, scope projectScope, issueID string, received int64) (bool, error) {
	var first bool
	day := time.UnixMilli(received).Truncate(24 * time.Hour).Unix()
	err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM error_counts_1h c WHERE c.issue_id=i.id AND c.ts>=?)`+scopedIssue,
		day, scope.workspace, scope.project, issueID).Scan(&first)
	return first, storeError(err)
}

// recordActivity adds an envelope's counted events to the project's hour and moves its last event (S4-ISS-8).
func recordActivity(ctx context.Context, tx *db.Tx, scope projectScope, received, events int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE error_projects SET last_event_ms=max(COALESCE(last_event_ms,0),?)
		WHERE workspace_id=? AND id=? AND deleted_ms IS NULL`, received, scope.workspace, scope.project)
	if err := requireChange(res, err); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO error_project_counts_1h (project_id, ts, n) VALUES (?,?,?)
		ON CONFLICT (project_id, ts) DO UPDATE SET n=n+excluded.n`, scope.project, receiptHour(received), events)
	return err
}

func insertUserHash(ctx context.Context, tx *db.Tx, scope projectScope, issueID string, hash [16]byte) (bool, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO error_user_hashes (issue_id, h)
		SELECT i.id, ?`+scopedIssue+` ON CONFLICT (issue_id, h) DO NOTHING`,
		hash[:], scope.workspace, scope.project, issueID)
	return changed(res, err)
}

func readIssueFingerprint(ctx context.Context, q db.Querier, scope projectScope, fingerprint string) (issueRow, error) {
	return scanIssue(q.QueryRowContext(ctx, `SELECT `+issueColumns+` FROM error_issues i JOIN error_projects p ON p.id=i.project_id
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL AND i.fingerprint=?`, scope.workspace, scope.project, fingerprint))
}

func ordinaryIssues(ctx context.Context, q db.Querier, scope projectScope) (int64, error) {
	var count int64
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM error_issues i JOIN error_projects p ON p.id=i.project_id
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL AND i.fingerprint<>?`,
		scope.workspace, scope.project, fallbackFingerprint).Scan(&count)
	return count, err
}

func updateIssue(ctx context.Context, tx *db.Tx, scope projectScope, i issueRow) error {
	envs := i.environments
	if envs == nil {
		envs = []string{}
	}
	env, err := json.Marshal(envs)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE error_issues SET level=?, status=?, first_seen_ms=?, last_seen_ms=?,
		event_count=?, user_count=?, environments=?, first_release=?, last_release=?, last_env=?,
		resolved_ms=?, resolved_in_release=?, ignored_until_ms=?, ignore_until_count=?, last_received_ms=?,
		regressed_ms=?, regression_count=?, pending_alert=?, updated=? WHERE id=(SELECT i.id`+scopedIssue+`)`,
		i.level, i.status, i.firstSeen, i.lastSeen, i.eventCount, i.userCount, string(env), i.firstRelease,
		i.lastRelease, i.lastEnv, i.resolved, i.resolvedInRelease, i.ignoredUntil, i.ignoreUntilCount, i.lastReceived,
		i.regressed, i.regressionCount, i.pendingAlert, tx.Now().UnixMilli(), scope.workspace, scope.project, i.id)
	return requireChange(res, err)
}

func eventExists(ctx context.Context, q db.Querier, scope projectScope, id string) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM error_events e JOIN error_projects p ON p.id=e.project_id
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL AND e.id=?)`,
		scope.workspace, scope.project, id).Scan(&found)
	return found, err
}

func trimIssueEvents(ctx context.Context, tx *db.Tx, scope projectScope, issueID string) (int64, error) {
	rows, err := tx.QueryContext(ctx, `DELETE FROM error_events WHERE project_id=? AND issue_id=(SELECT i.id`+scopedIssue+`)
		AND id IN (SELECT id FROM error_events WHERE project_id=? AND issue_id=? ORDER BY ts_ms DESC,id DESC LIMIT -1 OFFSET ?)
		RETURNING size`, scope.project, scope.workspace, scope.project, issueID, scope.project, issueID, eventsPerIssue)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var total int64
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
		total += n
	}
	return total, rows.Err()
}

// evictEvents deletes the project's oldest events, those received before received, until they free want bytes. It
// deletes none when at most limit of them free less than need. It returns the bytes and rows freed.
func evictEvents(ctx context.Context, tx *db.Tx, scope projectScope, received, want, need, limit int64) (freed, n int64, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT e.id,e.size FROM error_events e JOIN error_projects p ON p.id=e.project_id
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL AND e.received_ms<?
		ORDER BY e.received_ms,e.id LIMIT ?`, scope.workspace, scope.project, received, limit)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var ids []string
	for freed < want && rows.Next() {
		var id string
		var size int64
		if err := rows.Scan(&id, &size); err != nil {
			return 0, 0, err
		}
		ids = append(ids, id)
		freed += size
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || freed < need {
		return 0, 0, err
	}
	for _, id := range ids {
		if err := deleteEvent(ctx, tx, scope, id); err != nil {
			return 0, 0, err
		}
	}
	return freed, int64(len(ids)), nil
}

func deleteEvent(ctx context.Context, tx *db.Tx, scope projectScope, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM error_events WHERE id=? AND project_id=(
		SELECT id FROM error_projects WHERE workspace_id=? AND id=? AND deleted_ms IS NULL)`, id, scope.workspace, scope.project)
	return err
}

func setStoredBytes(ctx context.Context, tx *db.Tx, scope projectScope, amount int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE error_projects SET stored_bytes=? WHERE workspace_id=? AND id=? AND deleted_ms IS NULL`,
		amount, scope.workspace, scope.project)
	return requireChange(res, err)
}

func totalStored(ctx context.Context, q db.Querier) (int64, error) {
	var total int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(sum(stored_bytes),0) FROM error_projects`).Scan(&total)
	return total, err
}

func setDigest(ctx context.Context, tx *db.Tx, scope projectScope, window, count int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE error_projects SET digest_window_ms=?, digest_count=?
		WHERE workspace_id=? AND id=? AND deleted_ms IS NULL`, window, count, scope.workspace, scope.project)
	return requireChange(res, err)
}

// The engine's mute callback supplies only the globally unique source ID.
func projectMute(ctx context.Context, q db.Querier, id string) (*int64, error) {
	var stamp *int64
	err := q.QueryRowContext(ctx, `SELECT muted_until_ms FROM error_projects WHERE id=? AND deleted_ms IS NULL`, id).Scan(&stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return stamp, err
}

func storeError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}

func changed(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n != 0, err
}

func requireChange(result sql.Result, err error) error {
	ok, err := changed(result, err)
	if err == nil && !ok {
		return db.ErrNotFound
	}
	return err
}
