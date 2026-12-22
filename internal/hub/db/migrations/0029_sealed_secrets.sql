-- +goose Up
-- The request body of a site check, sealed with the hub key (keyring field sites.body_sealed, S2-API-21). The hub seals
-- the bodies of the old column at its next start and leaves that column empty.
ALTER TABLE sites ADD COLUMN body_sealed TEXT NOT NULL DEFAULT '';

-- The key of the recovery code hashes, sealed with the hub key (keyring field settings.recovery_key, S18-OTP-4). The hub
-- creates it at its next start and adds it to the hashes stored before.
ALTER TABLE settings ADD COLUMN recovery_key TEXT NOT NULL DEFAULT '';
