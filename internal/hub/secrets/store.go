package secrets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

const keyCheckPlain = "watchet-key-check-v1"

// Verify checks a persisted key check without writing it.
func (k *Keyring) Verify(value string) error {
	if value == "" {
		return nil
	}
	plain, err := k.Open("settings", "key_check", "global", value)
	if err != nil || string(plain) != keyCheckPlain {
		return fmt.Errorf("encryption key does not match this database (key id %s)", displayKID(value))
	}
	return nil
}

// Check verifies the keyring against the database and maintains the key check.
func (k *Keyring) Check(ctx context.Context, d *db.DB) error {
	return d.Write(ctx, k.checkTransaction)
}

func (k *Keyring) checkTransaction(tx *db.Tx) error {
	ctx := tx.Context()
	s, err := settings.Get(ctx, tx)
	if err != nil {
		return err
	}
	if err := k.Verify(s.KeyCheck); err != nil {
		return err
	}
	if id, _ := splitEnvelope(s.KeyCheck); id != k.ActiveID() {
		sealed, err := k.Seal("settings", "key_check", "global", []byte(keyCheckPlain))
		if err != nil {
			return err
		}
		if err := settings.SetKeyCheck(ctx, tx, sealed); err != nil {
			return err
		}
	}
	var missing []string
	for _, f := range k.fields {
		counts, err := k.missingKeys(ctx, tx, f)
		if err != nil {
			return err
		}
		for id, count := range counts {
			missing = append(missing, fmt.Sprintf("%s.%s: %s (%d rows)", f.table, f.column, id, count))
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return errors.New(strings.Join(missing, "; "))
	}
	return nil
}

func (k *Keyring) missingKeys(ctx context.Context, q db.Querier, f field) (map[string]int, error) {
	// Both identifiers are checked on registration and quoted for SQL keywords.
	query := `SELECT "` + f.column + `" FROM "` + f.table + `" WHERE "` + f.column + `" <> ''`
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	counts := make(map[string]int)
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		id := displayKID(value)
		if _, found := k.keys[id]; !found {
			counts[id]++
		}
	}
	return counts, rows.Err()
}
