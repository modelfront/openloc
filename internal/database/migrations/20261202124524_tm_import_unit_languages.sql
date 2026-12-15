-- +goose Up

-- What a kept unit needs to be written back as a TMX unit: its language pair,
-- and its text with inline tags ('' when the text has none).
ALTER TABLE tm_import_units
    ADD COLUMN source_language text NOT NULL DEFAULT '',
    ADD COLUMN target_language text NOT NULL DEFAULT '',
    ADD COLUMN source_rich_text text NOT NULL DEFAULT '',
    ADD COLUMN target_rich_text text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE tm_import_units
    DROP COLUMN source_language,
    DROP COLUMN target_language,
    DROP COLUMN source_rich_text,
    DROP COLUMN target_rich_text;
