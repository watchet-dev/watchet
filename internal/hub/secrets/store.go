package secrets

import (
	"context"
	"database/sql"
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
	counts, err := keyCounts(ctx, q, f)
	for id := range k.keys {
		delete(counts, id)
	}
	return counts, err
}

// Usage describes the number of rows using a key in one encrypted field.
type Usage struct {
	Table, Column, KID string
	Rows               int
}

// UsedKeys returns the per-field key usage in the supplied database.
func (k *Keyring) UsedKeys(ctx context.Context, q db.Querier) ([]Usage, error) {
	var uses []Usage
	for _, f := range k.fields {
		counts, err := keyCounts(ctx, q, f)
		if err != nil {
			return nil, err
		}
		for id, count := range counts {
			uses = append(uses, Usage{f.table, f.column, id, count})
		}
	}
	slices.SortFunc(uses, func(a, b Usage) int {
		return strings.Compare(a.Table+"."+a.Column+"/"+a.KID, b.Table+"."+b.Column+"/"+b.KID)
	})
	return uses, nil
}

func keyCounts(ctx context.Context, q db.Querier, f field) (map[string]int, error) {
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
		counts[displayKID(value)]++
	}
	return counts, rows.Err()
}

// Reencrypt reseals every encrypted field value in the supplied transaction.
func (k *Keyring) Reencrypt(ctx context.Context, tx *db.Tx) (int64, error) {
	var total int64
	for _, f := range k.fields {
		n, err := k.reencryptField(ctx, tx, f)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

func (k *Keyring) reencryptField(ctx context.Context, tx *db.Tx, f field) (int64, error) {
	// Table and column identifiers were validated during keyring registration.
	table, column := `"`+f.table+`"`, `"`+f.column+`"`
	var total int64
	var after string
	for {
		rows, err := tx.QueryContext(ctx, `SELECT id,`+column+` FROM `+table+` WHERE `+column+`<>'' AND id>? ORDER BY id LIMIT 500`, after)
		if err != nil {
			return 0, err
		}
		batch, err := scanEnvelopes(rows)
		if err != nil {
			return 0, err
		}
		for _, v := range batch {
			plain, err := k.Open(f.table, f.column, v.id, v.value)
			if err != nil {
				return 0, err
			}
			sealed, err := k.Seal(f.table, f.column, v.id, plain)
			clear(plain)
			if err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET `+column+`=? WHERE id=?`, sealed, v.id); err != nil {
				return 0, err
			}
			after = v.id
			total++
		}
		if len(batch) < 500 {
			return total, nil
		}
	}
}

type envelopeRow struct{ id, value string }

func scanEnvelopes(rows *sql.Rows) (batch []envelopeRow, err error) {
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var v envelopeRow
		if err := rows.Scan(&v.id, &v.value); err != nil {
			return nil, err
		}
		batch = append(batch, v)
	}
	return batch, rows.Err()
}
