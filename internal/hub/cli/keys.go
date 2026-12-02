package cli

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

func (c command) keyring() (*secrets.Keyring, error) {
	keys, err := secrets.LoadExisting(c.cfg.DataDir, c.cfg.EncryptionKey, c.cfg.EncryptionKeysOld, c.log)
	if err != nil {
		return nil, err
	}
	return keys, app.RegisterSecrets(keys)
}

func (c command) key(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	switch args[0] {
	case "generate":
		var raw [32]byte
		rand.Read(raw[:])
		_, err := fmt.Fprintf(c.output, "%x\n", raw)
		return err
	case "status":
		return c.maintenance(false, func() error {
			keys, err := c.keyring()
			if err != nil {
				return err
			}
			return db.Inspect(ctx, c.path(), func(ctx context.Context, q db.Querier) error { return c.keyStatus(ctx, q, keys) })
		})
	case "reencrypt":
		return c.maintenance(true, func() error {
			keys, err := c.keyring()
			if err != nil {
				return err
			}
			return c.writer(ctx, func(d *db.DB) error { return c.reencrypt(ctx, d, keys) })
		})
	default:
		return errUsage
	}
}

func (c command) keyStatus(ctx context.Context, q db.Querier, keys *secrets.Keyring) error {
	rows, err := keys.UsedKeys(ctx, q)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(c.output, "active %s\nkids %s\n", keys.ActiveID(), strings.Join(keys.KIDs(), " ")); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(c.output, "%s.%s %s %d\n", row.Table, row.Column, row.KID, row.Rows); err != nil {
			return err
		}
	}
	return nil
}

func (c command) reencrypt(ctx context.Context, d *db.DB, keys *secrets.Keyring) error {
	var count int64
	err := d.Write(ctx, func(tx *db.Tx) error {
		var err error
		count, err = keys.Reencrypt(ctx, tx)
		if err != nil || count == 0 {
			return err // a repeated run that changed nothing leaves no audit row
		}
		return access.Audit(ctx, tx, access.Entry{
			Actor: "cli", Action: "key.reencrypt", TargetType: "keyring", TargetID: keys.ActiveID(),
			Meta: struct {
				KID  string `json:"kid"`
				Rows int64  `json:"rows"`
			}{keys.ActiveID(), count},
		})
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.output, "Reencrypted %d rows\n", count)
	return err
}
