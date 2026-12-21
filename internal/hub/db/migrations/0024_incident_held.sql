-- +goose Up
-- The message a mute held back: '' for none, else the event to send when the mute ends (S1-ENG-12).
ALTER TABLE incidents ADD COLUMN held TEXT NOT NULL DEFAULT '' CHECK (held IN ('', 'opened', 'escalated'));
