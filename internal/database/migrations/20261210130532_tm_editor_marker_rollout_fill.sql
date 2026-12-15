-- +goose NO TRANSACTION
-- +goose Up
-- A server of an older release writes the marker created_by = 'human' (and
-- updated_by = 'human') for an editor entry while a deploy rolls out. Those
-- entries become origin 'editor' with no creator and no last editor, as the
-- entries before them: from this release on, nothing reads the marker. Each
-- batch of 10000 ids commits on its own, so an editor write waits for one
-- batch at most. The update is idempotent, so a re-run after a partial
-- failure is safe.
-- +goose StatementBegin
CREATE OR REPLACE PROCEDURE tm_fill_editor_marker_rows()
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

CALL tm_fill_editor_marker_rows();
DROP PROCEDURE tm_fill_editor_marker_rows();

-- +goose Down
-- Nothing to restore: the previous release reads an empty label as no person
-- and origin 'editor' as an editor entry, as it reads the marker.
SELECT 1;
