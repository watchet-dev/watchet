package sites

import (
	"context"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

const (
	siteTable    = "sites"
	headerColumn = "headers"
	bodyColumn   = "body_sealed"
	sealBatch    = 100
)

// RegisterSecrets declares the encrypted fields of sites.
func RegisterSecrets(keys *secrets.Keyring) error {
	if err := keys.RegisterField(siteTable, headerColumn); err != nil {
		return err
	}
	return keys.RegisterField(siteTable, bodyColumn)
}

func sealBody(keys *secrets.Keyring, id, body string) (string, error) {
	if body == "" {
		return "", nil
	}
	return keys.Seal(siteTable, bodyColumn, id, []byte(body))
}

// requestBody returns the body of a site as read from the database, or of one that is not stored yet.
func (s *Service) requestBody(site Site) (string, error) {
	if site.bodyEnvelope == "" {
		return site.Body, nil
	}
	plain, err := s.keys.Open(siteTable, bodyColumn, site.ID, site.bodyEnvelope)
	return string(plain), err
}

// SealBodies seals the request bodies that a hub before S2-API-21 stored as plain text. It runs at every start, before
// checks and requests, and changes nothing once they are sealed.
func SealBodies(ctx context.Context, d *db.DB, keys *secrets.Keyring) error {
	for {
		var n int
		err := d.Write(ctx, func(tx *db.Tx) error {
			var err error
			n, err = sealBodies(ctx, tx, keys)
			return err
		})
		if err != nil || n < sealBatch {
			return err
		}
	}
}

func sealBodies(ctx context.Context, tx *db.Tx, keys *secrets.Keyring) (n int, err error) {
	sites, err := plainBodies(ctx, tx, sealBatch)
	if err != nil {
		return 0, err
	}
	if len(sites) == 0 {
		return 0, nil
	}
	// SQLite leaves the old text in the freed parts of the file unless it is told to clear them.
	restore, err := clearFreed(ctx, tx)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, restore()) }()
	for _, site := range sites {
		sealed, err := sealBody(keys, site.ID, site.Body)
		if err != nil {
			return 0, err
		}
		if err := storeSealedBody(ctx, tx, site.ID, sealed); err != nil {
			return 0, err
		}
	}
	return len(sites), nil
}
