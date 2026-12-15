-- +goose NO TRANSACTION
-- +goose Up
-- A target is NULL (none), text, or '' with its inline tags in
-- active_rich_text: the target of a segment made only of tags. '' without
-- tags is no target.
--
-- Each statement commits on its own. The backfill sets the older '' rows
-- without tags to NULL in batches of 10000 ids, each committed; the
-- statement-level job_translation_stats trigger moves them from text_state 1
-- to 0. The NOT VALID check then touches only the catalog (a brief ACCESS
-- EXCLUSIVE lock) and checks every write from there on; a second backfill
-- pass catches rows written in between, and VALIDATE scans under SHARE
-- UPDATE EXCLUSIVE, which lets reads and writes through. The backfill comes
-- first because a CHECK applies to every update of a row: an old '' row
-- would refuse a status or lock change until its batch committed. The IF
-- EXISTS guards make a re-run after a partial failure safe.
-- +goose StatementBegin
CREATE OR REPLACE PROCEDURE backfill_translations_blank_target()
LANGUAGE plpgsql AS $$
DECLARE
    last_id bigint := 0;
    max_id  bigint;
BEGIN
    SELECT coalesce(max(id), 0) INTO max_id FROM translations;
    WHILE last_id < max_id LOOP
        UPDATE translations
        SET active_text = NULL, active_rich_text = NULL
        WHERE id > last_id AND id <= last_id + 10000
          AND active_text = '' AND coalesce(active_rich_text, '') = '';
        last_id := last_id + 10000;
        COMMIT;
    END LOOP;
END $$;
-- +goose StatementEnd

CALL backfill_translations_blank_target();

ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_empty_target_has_tags;

ALTER TABLE translations
    ADD CONSTRAINT translations_empty_target_has_tags
    CHECK (active_text IS NULL OR active_text <> '' OR coalesce(active_rich_text, '') <> '') NOT VALID;

CALL backfill_translations_blank_target();
DROP PROCEDURE backfill_translations_blank_target();

ALTER TABLE translations VALIDATE CONSTRAINT translations_empty_target_has_tags;

-- +goose Down
-- The rows set to NULL stay NULL: '' and NULL both meant "no target" before
-- this migration.
ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_empty_target_has_tags;
