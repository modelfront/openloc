-- +goose NO TRANSACTION
-- +goose Up
-- An entry the editor wrote before the origin column holds the marker
-- created_by = 'human' and origin 'import'. It becomes origin 'editor' with no
-- creator, and a marker as last editor becomes no last editor: nothing recorded
-- who those people were. Each batch of 10000 ids commits on its own, so an
-- editor write waits for one batch at most. The update is idempotent, so a
-- re-run after a partial failure is safe. Servers of the previous release
-- still write the marker while a deploy rolls out; those entries keep reading
-- as the editor's with no creator.
-- +goose StatementBegin
CREATE OR REPLACE PROCEDURE tm_clear_editor_marker()
LANGUAGE plpgsql AS $$
DECLARE
    last_id bigint := 0;
    max_id  bigint;
BEGIN
    SELECT coalesce(max(id), 0) INTO max_id FROM translation_memory;
    WHILE last_id < max_id LOOP
        -- deploy-safe: the previous release reads an empty label as no person and origin 'editor' as an editor entry, the same as the marker.
        UPDATE translation_memory
        SET origin     = CASE WHEN created_by = 'human' THEN 'editor' ELSE origin END,
            created_by = CASE WHEN created_by = 'human' THEN '' ELSE created_by END,
            updated_by = CASE WHEN updated_by = 'human' THEN '' ELSE updated_by END
        WHERE id > last_id AND id <= last_id + 10000
          AND (created_by = 'human' OR updated_by = 'human');
        last_id := last_id + 10000;
        COMMIT;
    END LOOP;
END $$;
-- +goose StatementEnd

CALL tm_clear_editor_marker();
DROP PROCEDURE tm_clear_editor_marker();

-- The editor's writes find their entry through translation_memory_editor_dedupe,
-- in this release and the previous one; nothing names this index any more.
-- deploy-safe: the previous release's upserts name created_by = 'human' OR origin = 'editor', which only translation_memory_editor_dedupe serves.
DROP INDEX CONCURRENTLY IF EXISTS translation_memory_human_dedupe;

-- +goose Down
-- An editor entry with no creator gets the marker back, so the previous
-- release's index holds the same rows as before. Entries this release wrote
-- with a person as creator stay as they are: the index leaves them out, and
-- translation_memory_editor_dedupe still serves the editor's writes. Batches
-- of 10000 ids commit on their own, as in Up.
-- +goose StatementBegin
CREATE OR REPLACE PROCEDURE tm_restore_editor_marker()
LANGUAGE plpgsql AS $$
DECLARE
    last_id bigint := 0;
    max_id  bigint;
BEGIN
    SELECT coalesce(max(id), 0) INTO max_id FROM translation_memory;
    WHILE last_id < max_id LOOP
        UPDATE translation_memory SET created_by = 'human'
        WHERE id > last_id AND id <= last_id + 10000
          AND origin = 'editor' AND created_by = '';
        last_id := last_id + 10000;
        COMMIT;
    END LOOP;
END $$;
-- +goose StatementEnd

CALL tm_restore_editor_marker();
DROP PROCEDURE tm_restore_editor_marker();

DROP INDEX CONCURRENTLY IF EXISTS translation_memory_human_dedupe;
CREATE UNIQUE INDEX CONCURRENTLY translation_memory_human_dedupe
    ON translation_memory (tm_id, source_language, target_language, source_hash,
                           (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
    WHERE created_by = 'human';
