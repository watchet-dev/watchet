package api

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func listChannels(ctx context.Context, q db.Querier, s scope, before int64, id string, limit int) ([]channelRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+channelColumns+` FROM notification_channels
		WHERE workspace_id IS ? AND (created < ? OR created = ? AND id < ?)
		ORDER BY created DESC, id DESC LIMIT ?`, s.id, before, before, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []channelRow
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

func countChannels(ctx context.Context, q db.Querier, s scope) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM notification_channels WHERE workspace_id IS ?", s.id).Scan(&n)
	return n, err
}

// workspaceChannels is the channels quota usage of a workspace, counted as createChannel counts it.
func workspaceChannels(ctx context.Context, q db.Querier, workspaceID string) (int64, error) {
	return countChannels(ctx, q, scope{id: &workspaceID})
}

func insertChannel(ctx context.Context, tx *db.Tx, s scope, c channelRow) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO notification_channels
		(id, workspace_id, name, type, enabled, is_default, lang, tz, config, created_by, rid, created, updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, s.id, c.Name, c.Type, c.Enabled, c.IsDefault, c.Lang, c.TZ, c.envelope, c.CreatedBy, c.rid, now, now)
	return err
}

// channelColumnsWritable are the only columns updateChannel writes.
var channelColumnsWritable = map[string]bool{
	"name": true, "enabled": true, "is_default": true, "lang": true, "tz": true, "config": true, "updated": true,
}

func updateChannel(ctx context.Context, tx *db.Tx, id, column string, value any) error {
	if !channelColumnsWritable[column] {
		panic("api: unknown channel column " + column)
	}
	_, err := tx.ExecContext(ctx, `UPDATE notification_channels SET `+column+` = ? WHERE id = ?`, value, id)
	return err
}

// disableChannelsOf turns off the workspace's enabled channels that a user added and returns their ids.
func disableChannelsOf(ctx context.Context, tx *db.Tx, workspaceID, userID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `UPDATE notification_channels SET enabled = 0, updated = ?
		WHERE workspace_id = ? AND created_by = ? AND enabled = 1 RETURNING id`,
		tx.Now().UnixMilli(), workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func queryDeliveries(ctx context.Context, q db.Querier, where string, args ...any) ([]Delivery, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+alerting.DeliveryColumns+` FROM notifications_log WHERE `+where+`
		ORDER BY created DESC, id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Delivery
	for rows.Next() {
		d, err := alerting.ScanDelivery(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, d)
	}
	return items, rows.Err()
}

func readChannel(ctx context.Context, q db.Querier, s scope, id string) (channelRow, error) {
	return oneChannel(ctx, q, "workspace_id IS ? AND id = ?", s.id, id)
}

func channelByRID(ctx context.Context, q db.Querier, s scope, rid string) (channelRow, error) {
	return oneChannel(ctx, q, "workspace_id IS ? AND rid = ?", s.id, rid)
}

func oneChannel(ctx context.Context, q db.Querier, where string, args ...any) (channelRow, error) {
	c, err := scanChannel(q.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM notification_channels WHERE `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return c, db.ErrNotFound
	}
	return c, err
}
