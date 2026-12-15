-- +goose Up
-- The notes a file gives about all of its strings (an XLIFF <file> header or
-- <notes>), shown before the string's own notes. Kept apart from notes so the
-- editor's note marker and "Has note" filter count only a string's own
-- notes. Adding a column with a constant default touches only the catalog.
ALTER TABLE segments
    ADD COLUMN IF NOT EXISTS file_notes text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE segments
    DROP COLUMN IF EXISTS file_notes;
