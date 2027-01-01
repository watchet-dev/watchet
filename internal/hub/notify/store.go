package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

const (
	channelTable = "notification_channels"
	configColumn = "config"
)

// RegisterSecrets declares the channel config envelope before key verification.
func RegisterSecrets(keys *secrets.Keyring) error {
	return keys.RegisterField(channelTable, configColumn)
}

// ErrChannelNotFound indicates that a channel is absent from the requested scope.
var ErrChannelNotFound = errors.New("notification channel not found")

type channel struct {
	kind, envelope string
	enabled        bool
	lang, tz       string
}

func readChannel(ctx context.Context, q db.Querier, workspaceID *string, id string) (channel, error) {
	var ch channel
	err := q.QueryRowContext(ctx, `SELECT type, config, enabled, lang, tz FROM notification_channels
		WHERE workspace_id IS ? AND id = ?`, workspaceID, id).Scan(&ch.kind, &ch.envelope, &ch.enabled, &ch.lang, &ch.tz)
	if errors.Is(err, sql.ErrNoRows) {
		return channel{}, ErrChannelNotFound
	}
	return ch, err
}

type delivery struct {
	id          string
	workspaceID *string
	channelID   *string
	event       string
	title       string
	body        string
	attempts    int
}

// dueQuery keeps the workspace of the subquery out of the planner's sight (the unary plus): without fresh statistics
// SQLite would read the whole delivery history of the workspace for every pending row instead of the incident's.
const dueQuery = `SELECT n.id, n.workspace_id, n.channel_id, n.event, n.title, n.attempts
	FROM notifications_log n
	WHERE n.state = 'pending' AND n.next_attempt_ms <= ? AND n.event <> 'test'
	AND coalesce(n.channel_id, '') NOT IN (SELECT value FROM json_each(?))
	AND n.id NOT IN (SELECT value FROM json_each(?))
	AND (n.incident_id IS NULL OR n.channel_id IS NULL OR NOT EXISTS (
		SELECT 1 FROM notifications_log p
		WHERE p.incident_id = n.incident_id AND p.channel_id = n.channel_id AND +p.workspace_id IS n.workspace_id
			AND (p.created, p.id) < (n.created, n.id) AND p.state = 'pending'
	))
	ORDER BY n.event = 'report', n.created, n.id LIMIT 100`

// due lists up to 100 sendable rows, alerts before reports. Channels in busy already have a worker; their rows are left
// out so a backlog on one slow channel cannot fill the page and hold back the others. Rows in finished were sent
// already and only wait for their result to be written.
func due(ctx context.Context, q db.Querier, now time.Time, busy, finished []string) ([]delivery, error) {
	skip, err := json.Marshal(busy)
	if err != nil {
		return nil, err
	}
	sent, err := json.Marshal(finished)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, dueQuery, now.UnixMilli(), string(skip), string(sent))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pending []delivery
	for rows.Next() {
		var d delivery
		if err := rows.Scan(&d.id, &d.workspaceID, &d.channelID, &d.event, &d.title, &d.attempts); err != nil {
			return nil, err
		}
		pending = append(pending, d)
	}
	return pending, rows.Err()
}

func readPending(ctx context.Context, q db.Querier, d delivery, now time.Time) (string, bool, error) {
	var body string
	err := q.QueryRowContext(ctx, `SELECT body FROM notifications_log
		WHERE workspace_id IS ? AND id = ? AND state = 'pending' AND attempts = ? AND next_attempt_ms <= ?`,
		d.workspaceID, d.id, d.attempts, now.UnixMilli()).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return body, err == nil, err
}

func skipDelivery(ctx context.Context, tx *db.Tx, d delivery, detail string) (bool, error) {
	result, err := tx.ExecContext(ctx, `UPDATE notifications_log
		SET state = 'skipped', error = ?, next_attempt_ms = NULL, updated = ?
		WHERE workspace_id IS ? AND id = ? AND state = 'pending' AND attempts = ?`,
		detail, tx.Now().UnixMilli(), d.workspaceID, d.id, d.attempts)
	return changed(result, err)
}

func changed(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

// DeleteChannel marks pending rows skipped and removes a channel in the caller's transaction.
func DeleteChannel(ctx context.Context, tx *db.Tx, workspaceID *string, channelID string) (bool, error) {
	_, err := tx.ExecContext(ctx, `UPDATE notifications_log
		SET state = 'skipped', error = 'channel_deleted', next_attempt_ms = NULL, updated = ?
		WHERE workspace_id IS ? AND channel_id = ? AND state = 'pending'
		AND EXISTS (SELECT 1 FROM notification_channels WHERE workspace_id IS ? AND id = ?)`,
		tx.Now().UnixMilli(), workspaceID, channelID, workspaceID, channelID)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM notification_channels WHERE workspace_id IS ? AND id = ?", workspaceID, channelID)
	return changed(result, err)
}

func recordAttempt(ctx context.Context, tx *db.Tx, d delivery, attempt attemptResult, retry bool, delay time.Duration) (bool, error) {
	detail, success := attempt.error, attempt.ok
	channelError := detail
	now := tx.Now()
	state, status := "failed", "failed"
	var sent, next *int64
	switch {
	case success:
		state, status, channelError = "sent", "ok", "" // a note is about this message, the channel works
		ms := attempt.at.UnixMilli()
		sent = &ms
	case retry:
		state = "pending"
		ms := now.Add(delay).UnixMilli()
		next = &ms
	}
	counted := 1
	if attempt.uncounted {
		counted = 0
	}
	result, err := tx.ExecContext(ctx, `UPDATE notifications_log
		SET state = ?, error = ?, ref = ?, attempts = attempts + ?, sent_ms = ?, next_attempt_ms = ?, updated = ?
		WHERE workspace_id IS ? AND id = ? AND state = 'pending' AND attempts = ?`,
		state, detail, attempt.ref, counted, sent, next, now.UnixMilli(), d.workspaceID, d.id, d.attempts)
	applied, err := changed(result, err)
	if err != nil || !applied || retry {
		return applied, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE notification_channels SET last_status = ?, last_error = ?,
		last_sent_ms = coalesce(?, last_sent_ms) WHERE workspace_id IS ? AND id = ?`,
		status, channelError, sent, d.workspaceID, d.channelID)
	if err == nil && success {
		err = alerting.MarkDelivered(ctx, tx, d.id, attempt.at)
	}
	return applied, err
}

// SentMessage is a sent delivery as a button press on its message needs it (S16-TG-2).
type SentMessage struct {
	WorkspaceID *string
	IncidentID  *string
	ChannelID   *string
	Ref         string
}

// SentByID reads a delivery that was sent; db.ErrNotFound for any other.
func SentByID(ctx context.Context, q db.Querier, id string) (SentMessage, error) {
	var m SentMessage
	err := q.QueryRowContext(ctx, `SELECT workspace_id, incident_id, channel_id, ref FROM notifications_log
		WHERE id = ? AND state = 'sent'`, id).Scan(&m.WorkspaceID, &m.IncidentID, &m.ChannelID, &m.Ref)
	if errors.Is(err, sql.ErrNoRows) {
		return SentMessage{}, db.ErrNotFound
	}
	return m, err
}

func insertStandalone(ctx context.Context, tx *db.Tx, d delivery, next time.Time) error {
	ms := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO notifications_log
		(id, workspace_id, channel_id, event, state, next_attempt_ms, title, body, created, updated)
		VALUES (?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?)`,
		d.id, d.workspaceID, d.channelID, d.event, next.UnixMilli(), d.title, d.body, ms, ms)
	return err
}

func readSummary(ctx context.Context, tx *db.Tx, d delivery) (id string, m Message, err error) {
	var body string
	// The unary pluses leave only the index of pending rows, so the delivery history is not read.
	err = tx.QueryRowContext(ctx, `SELECT id, body FROM notifications_log
		WHERE +workspace_id IS ? AND +channel_id = ? AND event = 'summary' AND state = 'pending'
		ORDER BY created, id LIMIT 1`, d.workspaceID, d.channelID).Scan(&id, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", Message{}, nil
	}
	if err != nil {
		return "", Message{}, err
	}
	err = json.Unmarshal([]byte(body), &m)
	return id, m, err
}

func updateSummary(ctx context.Context, tx *db.Tx, d delivery, id, body string) error {
	_, err := tx.ExecContext(ctx, `UPDATE notifications_log SET body = ?, updated = ?
		WHERE workspace_id IS ? AND channel_id = ? AND id = ? AND state = 'pending'`,
		body, tx.Now().UnixMilli(), d.workspaceID, d.channelID, id)
	return err
}

func delaySummary(ctx context.Context, tx *db.Tx, d delivery, next time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE notifications_log SET next_attempt_ms = ?, updated = ?
		WHERE workspace_id IS ? AND id = ? AND state = 'pending' AND attempts = ?`,
		next.UnixMilli(), tx.Now().UnixMilli(), d.workspaceID, d.id, d.attempts)
	return err
}

// delayReports moves every due report of a channel to next, when the channel may send again. The unary pluses leave only
// the index of pending rows, as in readSummary.
func delayReports(ctx context.Context, tx *db.Tx, d delivery, next time.Time) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `UPDATE notifications_log SET next_attempt_ms = ?, updated = ?
		WHERE +workspace_id IS ? AND +channel_id = ? AND event = 'report' AND state = 'pending' AND next_attempt_ms <= ?`,
		next.UnixMilli(), now, d.workspaceID, d.channelID, now)
	return err
}

func skipInterruptedTests(ctx context.Context, tx *db.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE notifications_log
		SET state = 'skipped', error = 'test_interrupted', next_attempt_ms = NULL, updated = ?
		WHERE event = 'test' AND state = 'pending'`, tx.Now().UnixMilli())
	return err
}

func linkReport(ctx context.Context, tx *db.Tx, d delivery, reportID string) error {
	_, err := tx.ExecContext(ctx, "UPDATE notifications_log SET report_id = ? WHERE workspace_id IS ? AND id = ?", reportID, d.workspaceID, d.id)
	return err
}

// attachment reads the full list of a report, nil when the report is a short one or is gone.
func attachment(ctx context.Context, q db.Querier, d delivery) (*alerting.Attachment, error) {
	var stored string
	err := q.QueryRowContext(ctx, `SELECT r.report FROM notifications_log n JOIN report_sendings r ON r.id = n.report_id
		WHERE n.workspace_id IS ? AND n.id = ?`, d.workspaceID, d.id).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var a alerting.Attachment
	if err := json.Unmarshal([]byte(stored), &a); err != nil || a.CSV == "" {
		return nil, err
	}
	return &a, nil
}
