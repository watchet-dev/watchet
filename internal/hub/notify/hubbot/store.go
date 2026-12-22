package hubbot

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	channelTable = "notification_channels"
	configColumn = "config"
)

// link is one issued link (telegram_links).
type link struct {
	ID                        string
	WorkspaceID               *string
	CreatedBy                 string
	Name, Lang, TZ            string
	Enabled, IsDefault, Group bool
	ChatID                    *int64
	ChannelID                 *string
	Error                     string
	ExpiresMS                 int64
}

const linkColumns = `id, workspace_id, created_by, name, lang, tz, enabled, is_default, for_group, chat_id, channel_id,
	error, expires_ms`

func scanLink(row *sql.Row) (link, error) {
	var l link
	err := row.Scan(&l.ID, &l.WorkspaceID, &l.CreatedBy, &l.Name, &l.Lang, &l.TZ, &l.Enabled, &l.IsDefault, &l.Group,
		&l.ChatID, &l.ChannelID, &l.Error, &l.ExpiresMS)
	if errors.Is(err, sql.ErrNoRows) {
		return link{}, db.ErrNotFound
	}
	return l, err
}

func insertLink(ctx context.Context, tx *db.Tx, l link, hash []byte) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO telegram_links
		(id, code_hash, workspace_id, created_by, name, lang, tz, enabled, is_default, for_group, expires_ms, created, updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, hash, l.WorkspaceID, l.CreatedBy, l.Name, l.Lang, l.TZ, l.Enabled, l.IsDefault, l.Group, l.ExpiresMS, now, now)
	return err
}

func linkByID(ctx context.Context, q db.Querier, workspaceID *string, id string) (link, error) {
	return scanLink(q.QueryRowContext(ctx, `SELECT `+linkColumns+` FROM telegram_links WHERE workspace_id IS ? AND id = ?`,
		workspaceID, id))
}

func linkByHash(ctx context.Context, tx *db.Tx, hash []byte) (link, error) {
	return scanLink(tx.QueryRowContext(ctx, `SELECT `+linkColumns+` FROM telegram_links WHERE code_hash = ?`, hash))
}

func connectLink(ctx context.Context, tx *db.Tx, id string, chat int64, channelID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE telegram_links SET chat_id = ?, channel_id = ?, error = '', updated = ? WHERE id = ?`,
		chat, channelID, tx.Now().UnixMilli(), id)
	return err
}

func failLink(ctx context.Context, tx *db.Tx, id, code string) error {
	_, err := tx.ExecContext(ctx, `UPDATE telegram_links SET error = ?, updated = ? WHERE id = ?`, code, tx.Now().UnixMilli(), id)
	return err
}

// moveLinks points the links used from a group at the supergroup it became, so Start there repeats the reply.
func moveLinks(ctx context.Context, tx *db.Tx, from, to int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE telegram_links SET chat_id = ?, updated = ? WHERE chat_id = ?`,
		to, tx.Now().UnixMilli(), from)
	return err
}

// pruneLinks deletes links that expired more than a day ago; a link is only needed while it can be used or
// its form is still open.
func pruneLinks(ctx context.Context, tx *db.Tx) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM telegram_links WHERE expires_ms < ?`, tx.Now().Add(-24*time.Hour).UnixMilli())
	return err
}

type newChannel struct {
	ID                 string
	WorkspaceID        *string
	CreatedBy          string
	Name, Lang, TZ     string
	Enabled, IsDefault bool
	Config             string
}

func insertChannel(ctx context.Context, tx *db.Tx, c newChannel) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO notification_channels
		(id, workspace_id, name, type, enabled, is_default, config, lang, tz, created_by, created, updated)
		VALUES (?, ?, ?, 'telegram', ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.WorkspaceID, c.Name, c.Enabled, c.IsDefault, c.Config, c.Lang, c.TZ, c.CreatedBy, now, now)
	return err
}

func countChannels(ctx context.Context, q db.Querier, workspaceID *string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM notification_channels WHERE workspace_id IS ?", workspaceID).Scan(&n)
	return n, err
}

func channelExists(ctx context.Context, q db.Querier, workspaceID *string, id string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM notification_channels WHERE workspace_id IS ? AND id = ?",
		workspaceID, id).Scan(&n)
	return n > 0, err
}

type sealedChannel struct{ ID, Config string }

func telegramChannels(ctx context.Context, q db.Querier) ([]sealedChannel, error) {
	rows, err := q.QueryContext(ctx, "SELECT id, config FROM notification_channels WHERE type = 'telegram'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sealedChannel
	for rows.Next() {
		var c sealedChannel
		if err := rows.Scan(&c.ID, &c.Config); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func setChannelConfig(ctx context.Context, tx *db.Tx, id, sealed string) error {
	_, err := tx.ExecContext(ctx, "UPDATE notification_channels SET config = ?, updated = ? WHERE id = ?",
		sealed, tx.Now().UnixMilli(), id)
	return err
}

// channelOfPress is the stored config and locale of the channel a pressed alert was sent to.
type channelOfPress struct {
	ID, Config, Lang, TZ string
	Enabled              bool
}

func pressChannel(ctx context.Context, q db.Querier, id string) (channelOfPress, error) {
	var c channelOfPress
	err := q.QueryRowContext(ctx, "SELECT id, config, lang, tz, enabled FROM notification_channels WHERE id = ? AND type = 'telegram'", id).
		Scan(&c.ID, &c.Config, &c.Lang, &c.TZ, &c.Enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return channelOfPress{}, db.ErrNotFound
	}
	return c, err
}

// recordPress keeps the ID of a button press for a day and reports whether it is new (S16-TG-6).
func recordPress(ctx context.Context, tx *db.Tx, id string) (bool, error) {
	now := tx.Now()
	if _, err := tx.ExecContext(ctx, "DELETE FROM telegram_presses WHERE created < ?", now.Add(-24*time.Hour).UnixMilli()); err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO telegram_presses (id, created) VALUES (?, ?) ON CONFLICT (id) DO NOTHING",
		id, now.UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func markChannelFailed(ctx context.Context, tx *db.Tx, id, text string) error {
	_, err := tx.ExecContext(ctx, "UPDATE notification_channels SET last_status = 'failed', last_error = ? WHERE id = ?", text, id)
	return err
}
