package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func ruleExists(ctx context.Context, q db.Querier, s scope, kind, targetType, targetID string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM alert_rules WHERE workspace_id IS ? AND kind = ?
		AND target_type = ? AND target_id = ?`, s.id, kind, targetType, targetID).Scan(&n)
	return n > 0, err
}

func insertRule(ctx context.Context, tx *db.Tx, r Rule, workspaceID *string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO alert_rules (id, workspace_id, name, kind, target_type, target_id,
		threshold, duration_s, repeat_s, enabled, created, updated) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, workspaceID, r.Name, r.Kind, r.TargetType, r.TargetID, r.Threshold, r.DurationS, r.RepeatS, r.Enabled, now, now)
	return err
}

// ruleFieldColumns are the only columns updateRule writes.
var ruleFieldColumns = map[string]bool{"name": true, "threshold": true, "duration_s": true, "repeat_s": true, "enabled": true, "updated": true}

func updateRule(ctx context.Context, tx *db.Tx, id, column string, value any) error {
	if !ruleFieldColumns[column] {
		panic("api: unknown rule column " + column)
	}
	_, err := tx.ExecContext(ctx, `UPDATE alert_rules SET `+column+` = ? WHERE id = ?`, value, id)
	return err
}

func deleteRule(ctx context.Context, tx *db.Tx, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM alert_rules WHERE id = ?", id)
	return err
}

func queryIncidents(ctx context.Context, q db.Querier, where string, args ...any) ([]Incident, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+incidentColumns+` FROM incidents WHERE `+where+`
		ORDER BY started_ms DESC, id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Incident
	for rows.Next() {
		i, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

func ackIncident(ctx context.Context, tx *db.Tx, id string) error {
	_, err := tx.ExecContext(ctx, "UPDATE incidents SET acked = 1, updated = ? WHERE id = ?", tx.Now().UnixMilli(), id)
	return err
}

func (a *Routes) withChannels(ctx context.Context, q db.Querier, r *Rule) error {
	rows, err := q.QueryContext(ctx, "SELECT channel_id FROM alert_rule_channels WHERE rule_id = ? ORDER BY channel_id", r.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	r.ChannelIDs = []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		r.ChannelIDs = append(r.ChannelIDs, id)
	}
	return rows.Err()
}

func (a *Routes) readRule(ctx context.Context, q db.Querier, s scope, id string) (Rule, error) {
	r, err := a.scanRule(q.QueryRowContext(ctx, `SELECT `+ruleColumns+` FROM alert_rules
		WHERE workspace_id IS ? AND id = ?`, s.id, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, db.ErrNotFound
	}
	if err != nil {
		return r, err
	}
	return r, a.withChannels(ctx, q, &r)
}

func (a *Routes) queryRules(ctx context.Context, q db.Querier, where string, args ...any) ([]Rule, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+ruleColumns+` FROM alert_rules `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Rule
	for rows.Next() {
		rule, err := a.scanRule(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, rule)
	}
	return items, rows.Err()
}

// checkChannels requires every channel to belong to the rule's scope; any other id is not found.
func checkChannels(ctx context.Context, q db.Querier, s scope, ids []string) error {
	for _, id := range ids {
		var n int
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM notification_channels WHERE workspace_id IS ? AND id = ?", s.id, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return db.ErrNotFound
		}
	}
	return nil
}

func setChannels(ctx context.Context, tx *db.Tx, ruleID string, ids []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM alert_rule_channels WHERE rule_id = ?", ruleID); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO alert_rule_channels (rule_id, channel_id) VALUES (?, ?)", ruleID, id); err != nil {
			return err
		}
	}
	return nil
}

func readIncident(r *http.Request, q db.Querier, s scope, id string) (Incident, error) {
	i, err := scanIncident(q.QueryRowContext(r.Context(), `SELECT `+incidentColumns+` FROM incidents
		WHERE workspace_id IS ? AND id = ?`, s.id, id))
	if errors.Is(err, sql.ErrNoRows) {
		return i, db.ErrNotFound
	}
	return i, err
}
