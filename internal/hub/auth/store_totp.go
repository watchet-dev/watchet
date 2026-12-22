package auth

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// totpRow is a user's stored second factor: the sealed secret and the last accepted step.
type totpRow struct {
	sealed string
	step   int64
}

func loadTOTP(ctx context.Context, q db.Querier, userID string) (totpRow, error) {
	var row totpRow
	err := q.QueryRowContext(ctx, `SELECT totp_secret, totp_step FROM users WHERE id = ? AND totp_since IS NOT NULL`,
		userID).Scan(&row.sealed, &row.step)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return row, err
}

// storeTOTP turns two-factor sign-in on with a sealed secret and replaces the recovery codes; db.ErrNotFound when
// it is on already.
func storeTOTP(ctx context.Context, tx *db.Tx, userID, sealed string, step int64, hashes [][32]byte) error {
	now := tx.Now().UnixMilli()
	err := tx.QueryRowContext(ctx, `
		UPDATE users SET totp_secret = ?, totp_since = ?, totp_step = ?, updated = ?
		WHERE id = ? AND totp_since IS NULL RETURNING id`, sealed, now, step, now, userID).Scan(new(string))
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	if err != nil {
		return err
	}
	return replaceRecoveryCodes(ctx, tx, userID, hashes)
}

// clearTOTP turns two-factor sign-in off and deletes the recovery codes; false when it was off.
func clearTOTP(ctx context.Context, tx *db.Tx, userID string) (bool, error) {
	err := tx.QueryRowContext(ctx, `
		UPDATE users SET totp_secret = '', totp_since = NULL, totp_step = 0, updated = ?
		WHERE id = ? AND totp_since IS NOT NULL RETURNING id`, tx.Now().UnixMilli(), userID).Scan(new(string))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM totp_recovery_codes WHERE user_id = ?`, userID)
	return err == nil, err
}

// advanceTOTPStep records an accepted step; false when that step or a later one was accepted before.
func advanceTOTPStep(ctx context.Context, tx *db.Tx, userID string, step int64) (bool, error) {
	err := tx.QueryRowContext(ctx, `
		UPDATE users SET totp_step = ? WHERE id = ? AND totp_step < ? AND totp_since IS NOT NULL RETURNING id`,
		step, userID, step).Scan(new(string))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// useRecoveryCode marks an unused code as used; false when there is no such unused code.
func useRecoveryCode(ctx context.Context, tx *db.Tx, userID string, hash [32]byte) (bool, error) {
	err := tx.QueryRowContext(ctx, `
		UPDATE totp_recovery_codes SET used_ms = ? WHERE user_id = ? AND hash = ? AND used_ms IS NULL RETURNING user_id`,
		tx.Now().UnixMilli(), userID, hash[:]).Scan(new(string))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func replaceRecoveryCodes(ctx context.Context, tx *db.Tx, userID string, hashes [][32]byte) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM totp_recovery_codes WHERE user_id = ?`, userID); err != nil {
		return err
	}
	for _, hash := range hashes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO totp_recovery_codes (user_id, hash) VALUES (?, ?)`, userID, hash[:]); err != nil {
			return err
		}
	}
	return nil
}

// readRecoveryKey returns the sealed key of the recovery code hashes, "" before the first start with one.
func readRecoveryKey(ctx context.Context, q db.Querier) (string, error) {
	var sealed string
	err := q.QueryRowContext(ctx, `SELECT recovery_key FROM settings WHERE id = ?`, settingsRowID).Scan(&sealed)
	return sealed, err
}

func storeRecoveryKey(ctx context.Context, tx *db.Tx, sealed string) error {
	_, err := tx.ExecContext(ctx, `UPDATE settings SET recovery_key = ? WHERE id = ?`, sealed, settingsRowID)
	return err
}

type recoveryRow struct {
	user string
	hash []byte
}

func recoveryRows(ctx context.Context, q db.Querier) (found []recoveryRow, err error) {
	rows, err := q.QueryContext(ctx, `SELECT user_id, hash FROM totp_recovery_codes`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var row recoveryRow
		if err := rows.Scan(&row.user, &row.hash); err != nil {
			return nil, err
		}
		found = append(found, row)
	}
	return found, rows.Err()
}

func replaceRecoveryHash(ctx context.Context, tx *db.Tx, row recoveryRow, hash [32]byte) error {
	_, err := tx.ExecContext(ctx, `UPDATE totp_recovery_codes SET hash = ? WHERE user_id = ? AND hash = ?`,
		hash[:], row.user, row.hash)
	return err
}

// RecoveryCodesLeft counts a user's unused recovery codes.
func RecoveryCodesLeft(ctx context.Context, q db.Querier, userID string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM totp_recovery_codes WHERE user_id = ? AND used_ms IS NULL`,
		userID).Scan(&n)
	return n, err
}
