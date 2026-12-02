package secrets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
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
		exists, err := tableExists(ctx, q, f.table)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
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

// tableExists lets the key inventory read databases from before a field's table existed, such as an older
// backup being restored.
func tableExists(ctx context.Context, q db.Querier, table string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n)
	return n > 0, err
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

// Reencrypt reseals every encrypted field value not yet under the active key and returns how many it resealed.
func (k *Keyring) Reencrypt(ctx context.Context, tx *db.Tx) (int64, error) {
	var total int64
	for _, f := range k.fields {
		exists, err := tableExists(ctx, tx, f.table)
		if err != nil {
			return 0, err
		}
		if !exists {
			continue
		}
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
	// The cursor keeps the id's SQLite type: a TEXT cursor never matches INTEGER ids.
	var after any
	for {
		rows, err := tx.QueryContext(ctx, `SELECT id,`+column+` FROM `+table+` WHERE `+column+`<>'' AND (? IS NULL OR id>?) ORDER BY id LIMIT 500`, after, after)
		if err != nil {
			return 0, err
		}
		batch, err := scanEnvelopes(rows)
		if err != nil {
			return 0, err
		}
		for _, v := range batch {
			after = v.key
			if displayKID(v.value) == k.ActiveID() {
				continue // already under the active key: a repeated run changes nothing
			}
			plain, err := k.Open(f.table, f.column, v.id, v.value)
			if err != nil {
				return 0, err
			}
			sealed, err := k.Seal(f.table, f.column, v.id, plain)
			clear(plain)
			if err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET `+column+`=? WHERE id=?`, sealed, v.key); err != nil {
				return 0, err
			}
			total++
		}
		if len(batch) < 500 {
			return total, nil
		}
	}
}

type envelopeRow struct {
	key       any // the id as stored, for paging and the update
	id, value string
}

func scanEnvelopes(rows *sql.Rows) (batch []envelopeRow, err error) {
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var v envelopeRow
		if err := rows.Scan(&v.key, &v.value); err != nil {
			return nil, err
		}
		switch key := v.key.(type) {
		case int64:
			v.id = strconv.FormatInt(key, 10)
		case string:
			v.id = key
		case []byte:
			v.id = string(key)
			v.key = v.id
		default:
			return nil, fmt.Errorf("unsupported id type %T", key)
		}
		batch = append(batch, v)
	}
	return batch, rows.Err()
}
