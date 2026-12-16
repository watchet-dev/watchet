-- +goose Up
-- Stage 12: domain expiry. The check is on for existing sites and standalone targets (owner, 2026-12-16); an
-- automatic target keeps its own switch off and follows the switches of its linked sites (S12-CFG-1).
ALTER TABLE sites ADD COLUMN check_domain INTEGER NOT NULL DEFAULT 1 CHECK (check_domain IN (0, 1));

ALTER TABLE ssl_targets ADD COLUMN check_domain INTEGER NOT NULL DEFAULT 1 CHECK (check_domain IN (0, 1));
ALTER TABLE ssl_targets ADD COLUMN domain TEXT NOT NULL DEFAULT '' CHECK (length(domain) <= 253);
ALTER TABLE ssl_targets ADD COLUMN domain_expires_ms INTEGER;
ALTER TABLE ssl_targets ADD COLUMN domain_error TEXT NOT NULL DEFAULT '' CHECK (length(domain_error) <= 40);
ALTER TABLE ssl_targets ADD COLUMN domain_checked_ms INTEGER;
UPDATE ssl_targets SET check_domain = 0 WHERE auto_created = 1;

-- One row per name asked of a registry, shared by every workspace. state and expires_ms hold the last answer,
-- error the last failure (empty after an answer); pending means no answer yet.
CREATE TABLE domain_lookups (
    name       TEXT PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 253 AND name = lower(name)),
    state      TEXT NOT NULL CHECK (state IN ('pending', 'registered', 'absent', 'no_service', 'not_public')),
    expires_ms INTEGER,
    error      TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 40),
    source     TEXT NOT NULL DEFAULT '' CHECK (source IN ('', 'rdap', 'whois')),
    fails      INTEGER NOT NULL DEFAULT 0 CHECK (fails >= 0),
    checked_ms INTEGER NOT NULL,
    next_ms    INTEGER NOT NULL,
    CHECK (state <> 'pending' OR error <> ''),
    CHECK (state = 'registered' OR expires_ms IS NULL)
) STRICT, WITHOUT ROWID;
CREATE INDEX domain_lookups_next ON domain_lookups (next_ms);
