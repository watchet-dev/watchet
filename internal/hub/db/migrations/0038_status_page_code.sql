-- +goose Up
-- The address of a status page is /status/<code>/<slug> (S21-PG-1). The hub makes the code, unique in the hub; the slug
-- only names the page, so pages may share one.
ALTER TABLE status_pages RENAME COLUMN slug TO code;
ALTER TABLE status_pages ADD COLUMN slug TEXT NOT NULL DEFAULT 'status'
    CHECK (length(slug) BETWEEN 3 AND 64 AND slug NOT GLOB '*[^a-z0-9-]*');
UPDATE status_pages SET slug = code, code = lower(hex(randomblob(5)));
