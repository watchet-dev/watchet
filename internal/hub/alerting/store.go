package alerting

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type rule struct {
	ID      string
	Enabled bool
}

func readEffectiveRules(ctx context.Context, q db.Querier, workspace, sourceType, sourceID string, kinds []string, result map[string]RuleView) error {
	encoded, err := json.Marshal(kinds)
	if err != nil {
		return err
	}
	rows, err := q.QueryContext(ctx, `SELECT kind,id,threshold,duration_s,enabled,target_id <> ''
 FROM alert_rules WHERE ifnull(workspace_id,'')=? AND kind IN (SELECT value FROM json_each(?))
 AND target_type=? AND target_id IN ('',?) ORDER BY target_id`, workspace, string(encoded), sourceType, sourceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var view RuleView
		if err := rows.Scan(&kind, &view.ID, &view.Threshold, &view.DurationS, &view.Enabled, &view.Override); err != nil {
			return err
		}
		result[kind] = view
	}
	return rows.Err()
}

func matchRule(ctx context.Context, q db.Querier, scope *string, e Event) (rule, error) {
	var r rule
	err := q.QueryRowContext(ctx, `
		SELECT id, enabled FROM alert_rules
		WHERE workspace_id IS ? AND kind = ? AND target_type = ? AND target_id IN (?, '')
		ORDER BY target_id <> '' DESC LIMIT 1`, scope, e.Kind, e.SourceType, e.SourceID).Scan(&r.ID, &r.Enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return rule{Enabled: true}, nil
	}
	return r, err
}

func seedRule(ctx context.Context, tx *db.Tx, scope *string, id string, kind KindSpec) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO alert_rules (id, workspace_id, name, kind, target_type, threshold, duration_s, enabled, created, updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (ifnull(workspace_id, ''), kind, target_type, target_id) DO NOTHING`,
		id, scope, kind.Name, kind.Name, kind.SourceType, kind.Threshold, kind.DurationS, kind.DefaultOn, now, now)
	return err
}

func seedWorkspaces(ctx context.Context, q db.Querier) ([]string, error) {
	return queryStrings(ctx, q, "SELECT id FROM workspaces WHERE status <> 'deleted' ORDER BY id")
}

func queryStrings(ctx context.Context, q db.Querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

type incident struct {
	Event
	ID        string
	RuleID    *string
	StartedMS int64
	Held      string // the event a mute held back, "" for none
}

const incidentColumns = `id, coalesce(workspace_id, ''), source_type, source_id, detail_id,
	source_name, kind, severity, last_reason, url, coalesce(value, 0), rule_id, started_ms, held`

type scanner interface{ Scan(...any) error }

func scanIncident(row scanner) (incident, error) {
	var i incident
	err := row.Scan(&i.ID, &i.WorkspaceID, &i.SourceType, &i.SourceID, &i.DetailID,
		&i.SourceName, &i.Kind, &i.Severity, &i.Reason, &i.URL, &i.Value, &i.RuleID, &i.StartedMS, &i.Held)
	return i, err
}

func openIncident(ctx context.Context, q db.Querier, scope *string, key string) (incident, error) {
	i, err := scanIncident(q.QueryRowContext(ctx, "SELECT "+incidentColumns+" FROM incidents WHERE workspace_id IS ? AND state = 'open' AND dedupe_key = ?", scope, key))
	if errors.Is(err, sql.ErrNoRows) {
		return incident{}, nil
	}
	return i, err
}

// openSourceScopes discovers scopes for the scope-less ResolveAll API. Reads and
// writes of the actual incidents then use the discovered workspace filter.
func openSourceScopes(ctx context.Context, q db.Querier, sourceType, sourceID string) ([]string, error) {
	return queryStrings(ctx, q, "SELECT DISTINCT coalesce(workspace_id, '') FROM incidents WHERE source_type = ? AND source_id = ? AND state = 'open' LIMIT 2", sourceType, sourceID)
}

func openSource(ctx context.Context, q db.Querier, scope *string, sourceType, sourceID string) ([]incident, error) {
	return queryIncidents(ctx, q,
		"SELECT "+incidentColumns+" FROM incidents WHERE workspace_id IS ? AND source_type = ? AND source_id = ? AND state = 'open' ORDER BY id",
		scope, sourceType, sourceID)
}

func queryIncidents(ctx context.Context, q db.Querier, query string, args ...any) ([]incident, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []incident
	for rows.Next() {
		i, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// insertIncident reports a dedupe collision without swallowing other constraints.
func insertIncident(ctx context.Context, tx *db.Tx, scope *string, i incident, key string, point bool) (bool, error) {
	state := "open"
	var resolved *int64
	if point {
		state, resolved = "resolved", &i.StartedMS
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO incidents (id, workspace_id, source_type, source_id, detail_id, source_name, kind, rule_id,
			severity, state, point, dedupe_key, cause, last_reason, url, value, started_ms, resolved_ms,
			last_seen_ms, created, updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (dedupe_key) WHERE state = 'open' DO NOTHING`,
		i.ID, scope, i.SourceType, i.SourceID, i.DetailID, i.SourceName, i.Kind, i.RuleID, i.Severity, state,
		point, key, i.Reason, i.Reason, i.URL, i.Value, i.StartedMS, resolved, i.StartedMS, i.StartedMS, i.StartedMS)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func updateOpen(ctx context.Context, tx *db.Tx, scope *string, id string, e Event) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		UPDATE incidents SET event_count = event_count + 1, last_seen_ms = ?, last_reason = ?,
			value = ?, severity = ?, updated = ?
		WHERE workspace_id IS ? AND id = ? AND state = 'open'`,
		now, e.Reason, e.Value, e.Severity, now, scope, id)
	return err
}

func updateResolved(ctx context.Context, tx *db.Tx, scope *string, i incident) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		UPDATE incidents SET state = 'resolved', resolved_ms = ?, last_reason = ?, held = '', updated = ?
		WHERE workspace_id IS ? AND id = ? AND state = 'open'`, now, i.Reason, now, scope, i.ID)
	return err
}

func markNotified(ctx context.Context, tx *db.Tx, scope *string, id string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, "UPDATE incidents SET last_notified_ms = ?, held = '', updated = ? WHERE workspace_id IS ? AND id = ?", now, now, scope, id)
	return err
}

// MarkDelivered notes on the incident of a delivery that the message reached its channel; the first one counts
// (S1-DSH-3).
func MarkDelivered(ctx context.Context, tx *db.Tx, deliveryID string, at time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE incidents SET delivered_ms = ? WHERE delivered_ms IS NULL
		AND id = (SELECT incident_id FROM notifications_log WHERE id = ?)`, at.UnixMilli(), deliveryID)
	return err
}

func setHeld(ctx context.Context, tx *db.Tx, scope *string, id, event string) error {
	_, err := tx.ExecContext(ctx, "UPDATE incidents SET held = ?, updated = ? WHERE workspace_id IS ? AND id = ?",
		event, tx.Now().UnixMilli(), scope, id)
	return err
}

// heldIncidents is a platform-only traversal. Each incident carries its scope.
func heldIncidents(ctx context.Context, q db.Querier) ([]incident, error) {
	return queryIncidents(ctx, q, "SELECT "+incidentColumns+" FROM incidents WHERE state = 'open' AND held <> '' ORDER BY id")
}

// heldIncident reads one of heldIncidents again; none when it was resolved or released since.
func heldIncident(ctx context.Context, q db.Querier, id string) ([]incident, error) {
	return queryIncidents(ctx, q, "SELECT "+incidentColumns+" FROM incidents WHERE id = ? AND state = 'open' AND held <> ''", id)
}

// heldNotices is a platform-only traversal: of the single notices that windows held back, the first of each source and
// kind. A mute never marks one.
func heldNotices(ctx context.Context, q db.Querier) ([]incident, error) {
	return queryIncidents(ctx, q, "SELECT "+incidentColumns+` FROM incidents WHERE id IN (
			SELECT min(id) FROM incidents WHERE point = 1 AND held <> ''
			GROUP BY workspace_id, source_type, source_id, kind
		) ORDER BY id`)
}

// unmarkNotices takes the mark off every held notice of the event's source and kind and returns them, oldest first.
func unmarkNotices(ctx context.Context, tx *db.Tx, scope *string, e Event) ([]incident, error) {
	held, err := queryIncidents(ctx, tx, `
		UPDATE incidents SET held = '', updated = ?
		WHERE workspace_id IS ? AND source_type = ? AND source_id = ? AND kind = ? AND point = 1 AND held <> ''
		RETURNING `+incidentColumns, tx.Now().UnixMilli(), scope, e.SourceType, e.SourceID, e.Kind)
	slices.SortFunc(held, oldestFirst)
	return held, err
}

func oldestFirst(a, b incident) int { return strings.Compare(a.ID, b.ID) }

func ruleChannels(ctx context.Context, q db.Querier, scope *string, ruleID string) ([]string, error) {
	return queryStrings(ctx, q, `
		SELECT arc.channel_id FROM alert_rule_channels arc JOIN alert_rules r ON r.id = arc.rule_id
		WHERE r.workspace_id IS ? AND r.id = ? ORDER BY arc.channel_id`, scope, ruleID)
}

// channel is a routing target with the language and time zone its messages are written in.
type channel struct {
	ID       string
	Default  bool
	Failed   bool // the last message did not arrive
	Lang, TZ string
}

func enabledChannels(ctx context.Context, q db.Querier, scope *string) ([]channel, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, is_default, last_status = 'failed', lang, tz FROM notification_channels
		WHERE workspace_id IS ? AND enabled = 1 ORDER BY id`, scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var channels []channel
	for rows.Next() {
		var c channel
		if err := rows.Scan(&c.ID, &c.Default, &c.Failed, &c.Lang, &c.TZ); err != nil {
			return nil, err
		}
		channels = append(channels, c)
	}
	return channels, rows.Err()
}

func insertDelivery(ctx context.Context, tx *db.Tx, scope *string, id, incidentID, channelID, event, title, body string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO notifications_log (id, workspace_id, incident_id, channel_id, event, state, next_attempt_ms, title, body, created, updated)
		VALUES (?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?)`,
		id, scope, incidentID, channelID, event, now, title, body, now, now)
	return err
}

// The unary plus before workspace_id in the queries below keeps it out of the planner's sight: without fresh
// statistics SQLite would read the whole delivery history of the workspace instead of the incident's.

// waitingChannels are the channels with a message of the incident that is not sent yet.
func waitingChannels(ctx context.Context, q db.Querier, scope *string, id string) ([]string, error) {
	return queryStrings(ctx, q, `SELECT DISTINCT channel_id FROM notifications_log
		WHERE +workspace_id IS ? AND incident_id = ? AND channel_id IS NOT NULL AND state = 'pending'`, scope, id)
}

// recovery is a channel that hears about the end of an incident; Pending: it still has a message to send.
type recovery struct {
	channel
	Pending bool
}

// recoveryChannels are the channels told about the incident by any of its messages, those about to be told and
// those told by the summary their message was folded into (S1-ENG-14).
func recoveryChannels(ctx context.Context, q db.Querier, scope *string, id string) ([]recovery, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT c.id, c.lang, c.tz, max(n.state = 'pending')
		FROM notifications_log n
		JOIN notification_channels c ON c.id = n.channel_id AND +c.workspace_id IS ?
		WHERE +n.workspace_id IS ? AND n.incident_id = ? AND n.event IN ('opened', 'escalated', 'reminder')
			AND (n.state IN ('sent', 'pending') OR n.state = 'skipped' AND n.error = 'collapsed')
		GROUP BY c.id, c.lang, c.tz ORDER BY c.id`, scope, scope, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var channels []recovery
	for rows.Next() {
		var c recovery
		if err := rows.Scan(&c.ID, &c.Lang, &c.TZ, &c.Pending); err != nil {
			return nil, err
		}
		channels = append(channels, c)
	}
	return channels, rows.Err()
}

func skipPending(ctx context.Context, tx *db.Tx, scope *string, id, channelID string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE notifications_log SET state = 'skipped', error = 'superseded', next_attempt_ms = NULL, updated = ?
		WHERE workspace_id IS ? AND incident_id = ? AND channel_id = ? AND state = 'pending'
			AND event IN ('opened', 'escalated', 'reminder')`, tx.Now().UnixMilli(), scope, id, channelID)
	return err
}

// skipRecovery supersedes the unsent recoveries of the same condition on a channel, those of earlier incidents included:
// sent after a newer alert, they would say that a broken object works. Like the outbox, it reads the pending rows only.
func skipRecovery(ctx context.Context, tx *db.Tx, scope *string, key, channelID string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE notifications_log SET state = 'skipped', error = 'superseded', next_attempt_ms = NULL, updated = ?
		WHERE +workspace_id IS ? AND +channel_id = ? AND state = 'pending' AND event = 'resolved'
			AND EXISTS (SELECT 1 FROM incidents i WHERE i.id = +incident_id AND i.dedupe_key = ?)`,
		tx.Now().UnixMilli(), scope, channelID, key)
	return err
}

// skipAllPending supersedes every pending delivery of the incident on any channel.
func skipAllPending(ctx context.Context, tx *db.Tx, scope *string, id string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE notifications_log SET state = 'skipped', error = 'superseded', next_attempt_ms = NULL, updated = ?
		WHERE +workspace_id IS ? AND incident_id = ? AND state = 'pending'`, tx.Now().UnixMilli(), scope, id)
	return err
}

// reminderCandidates is a platform-only traversal. Each candidate carries its scope.
func reminderCandidates(ctx context.Context, q db.Querier, now time.Time) ([]incident, error) {
	return queryIncidents(ctx, q, "SELECT "+incidentColumns+reminderDue+" ORDER BY id", now.UnixMilli())
}

// reminderCandidate reads one of reminderCandidates again; none when it needs no reminder any more.
func reminderCandidate(ctx context.Context, q db.Querier, now time.Time, id string) ([]incident, error) {
	return queryIncidents(ctx, q, "SELECT "+incidentColumns+reminderDue+" AND id = ?", now.UnixMilli(), id)
}

const reminderDue = `
	FROM incidents i WHERE state = 'open' AND last_notified_ms IS NOT NULL AND EXISTS (
		SELECT 1 FROM alert_rules r WHERE r.id = i.rule_id AND r.workspace_id IS i.workspace_id
			AND r.repeat_s > 0 AND i.last_notified_ms + r.repeat_s * 1000 <= ?
	)`
