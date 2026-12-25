-- +goose Up
-- A status page may speak the language of the visitor's browser (S21-PG-1): lang takes 'auto' too. SQLite cannot alter a
-- CHECK, so a new column takes the place of the old one; stored pages keep their language.
ALTER TABLE status_pages ADD COLUMN lang_new TEXT NOT NULL DEFAULT 'auto' CHECK (lang_new IN ('auto', 'en', 'ru'));
UPDATE status_pages SET lang_new = lang;
ALTER TABLE status_pages DROP COLUMN lang;
ALTER TABLE status_pages RENAME COLUMN lang_new TO lang;
