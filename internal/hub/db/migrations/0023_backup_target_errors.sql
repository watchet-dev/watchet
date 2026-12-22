-- +goose Up
-- Stage 14: a storage change that cannot be applied says why and since when (S14-TGT-12). A repository on the old
-- storage remembers since when it could not be read, and a repository that started empty because of that waits for
-- "backup setup" on its server (S14-TGT-13).

ALTER TABLE backup_targets ADD COLUMN apply_error TEXT NOT NULL DEFAULT '' CHECK (length(apply_error) <= 32);
ALTER TABLE backup_targets ADD COLUMN apply_error_ms INTEGER;
ALTER TABLE backup_repos ADD COLUMN unreadable_since_ms INTEGER;
ALTER TABLE backup_repos ADD COLUMN setup_again INTEGER NOT NULL DEFAULT 0 CHECK (setup_again IN (0, 1));
