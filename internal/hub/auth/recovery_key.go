package auth

import (
	"context"
	"crypto/rand"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	settingsTable    = "settings"
	settingsRowID    = "global"
	recoveryKeyField = "recovery_key"
)

// KeyRecoveryCodes makes the hub's recovery key and adds it to the hashes stored without one. It runs at every start;
// once the key exists it changes nothing (S18-OTP-4).
func KeyRecoveryCodes(ctx context.Context, d *db.DB, keys Sealer) error {
	sealed, err := readRecoveryKey(ctx, d.Reader())
	if err != nil || sealed != "" {
		return err
	}
	return d.Write(ctx, func(tx *db.Tx) error {
		_, err := recoveryKey(ctx, tx, keys)
		return err
	})
}

func (s *Service) recoveryKey(ctx context.Context, tx *db.Tx) ([]byte, error) {
	if s.keys == nil {
		return nil, errors.New("keyring not configured")
	}
	return recoveryKey(ctx, tx, s.keys)
}

// recoveryKey opens the key of the recovery code hashes. The transaction that creates it also rewrites every older
// hash, so an empty column means that none of them has the key yet.
func recoveryKey(ctx context.Context, tx *db.Tx, keys Sealer) ([]byte, error) {
	sealed, err := readRecoveryKey(ctx, tx)
	if err != nil {
		return nil, err
	}
	if sealed != "" {
		return keys.Open(settingsTable, recoveryKeyField, settingsRowID, sealed)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	if sealed, err = keys.Seal(settingsTable, recoveryKeyField, settingsRowID, key); err != nil {
		return nil, err
	}
	rows, err := recoveryRows(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if err := replaceRecoveryHash(ctx, tx, row, keyedHash(key, row.hash)); err != nil {
			return nil, err
		}
	}
	return key, storeRecoveryKey(ctx, tx, sealed)
}
