-- +goose Up
-- status_from_file: a bilingual import read this row's status (confirmation,
-- lock) from the file. The translated SDLXLIFF export may then also remove a
-- confirmation or lock the file has; for any other row it only adds them.
-- A constant default makes the add a catalog-only change.
ALTER TABLE translations ADD COLUMN IF NOT EXISTS status_from_file boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE translations DROP COLUMN IF EXISTS status_from_file;
