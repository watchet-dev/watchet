-- +goose Up
-- Stage 18: TOTP two-factor sign-in. totp_secret is sealed with the hub key (keyring field users.totp_secret) and
-- empty while TOTP is off; totp_since is set exactly while it is on; totp_step is the last accepted 30-second step,
-- so a code is never accepted twice (S18-OTP-1).
ALTER TABLE users ADD COLUMN totp_secret TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN totp_since INTEGER;
ALTER TABLE users ADD COLUMN totp_step INTEGER NOT NULL DEFAULT 0 CHECK (totp_step >= 0);

ALTER TABLE workspaces ADD COLUMN totp_required INTEGER NOT NULL DEFAULT 0 CHECK (totp_required IN (0, 1));

-- Recovery codes are stored as SHA-256 of the user ID and the normalized code (S18-OTP-2).
CREATE TABLE totp_recovery_codes (
    user_id TEXT NOT NULL REFERENCES users (id),
    hash    BLOB NOT NULL CHECK (length(hash) = 32),
    used_ms INTEGER,
    PRIMARY KEY (user_id, hash)
) STRICT, WITHOUT ROWID;
