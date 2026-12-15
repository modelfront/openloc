-- +goose NO TRANSACTION
-- +goose Up
-- What a file says about a string, shown in the editor's Context section:
-- string_id is the string's own name in the file (a resource key, or a
-- spreadsheet cell), '' when the format has none; notes are the developer
-- comments written next to it; max_length is the most characters the file
-- allows the translation, NULL when it sets no limit.
--
-- Each statement commits on its own. The ADD COLUMN touches only the catalog,
-- so its lock is brief. Older Excel segments hold the parser's column mapping
-- as JSON in context ({"sheet":...}): no code reads it, and the Context
-- section would show it. A BEFORE INSERT trigger clears it on every new Excel
-- segment, since a server of the previous release still writes it while a
-- deploy rolls out; the backfill then clears the existing rows in batches of
-- 10000 ids, each committed. Excel context otherwise comes from the context
-- column the uploader chooses, which never holds that JSON, so the trigger
-- can stay. IF NOT EXISTS, OR REPLACE and the idempotent backfill make a
-- re-run after a partial failure safe.
ALTER TABLE segments
    ADD COLUMN IF NOT EXISTS string_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS notes text[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS max_length integer;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION segments_clear_xlsx_mapping() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM files WHERE id = NEW.file_id AND format = 'xlsx') THEN
        NEW.context := '';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS segments_clear_xlsx_mapping ON segments;
CREATE TRIGGER segments_clear_xlsx_mapping
    BEFORE INSERT ON segments
    FOR EACH ROW WHEN (NEW.context LIKE '{"sheet":%')
    EXECUTE FUNCTION segments_clear_xlsx_mapping();

-- +goose StatementBegin
CREATE OR REPLACE PROCEDURE clear_xlsx_segment_context()
LANGUAGE plpgsql AS $$
DECLARE
    last_id bigint := 0;
    max_id  bigint;
BEGIN
    SELECT coalesce(max(id), 0) INTO max_id FROM segments;
    WHILE last_id < max_id LOOP
        UPDATE segments s
        SET context = ''
        FROM files f
        WHERE s.id > last_id AND s.id <= last_id + 10000
          AND f.id = s.file_id
          AND f.format = 'xlsx'
          AND s.context LIKE '{"sheet":%';
        last_id := last_id + 10000;
        COMMIT;
    END LOOP;
END $$;
-- +goose StatementEnd

CALL clear_xlsx_segment_context();
DROP PROCEDURE clear_xlsx_segment_context();

-- +goose Down
-- The cleared Excel contexts stay cleared: no code reads them.
DROP TRIGGER IF EXISTS segments_clear_xlsx_mapping ON segments;
DROP FUNCTION IF EXISTS segments_clear_xlsx_mapping();
ALTER TABLE segments
    DROP COLUMN IF EXISTS max_length,
    DROP COLUMN IF EXISTS notes,
    DROP COLUMN IF EXISTS string_id;
