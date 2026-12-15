-- +goose NO TRANSACTION
-- +goose Up
-- A TM may serve a project in the reverse language pair (an en→it TM on an
-- it→en project), read only.

-- The reverse exact lookup matches a segment against the entry's target text.
-- The text is hashed: a btree refuses an index row over about 2.7 KB, and a
-- long target would then refuse its insert. The query compares the full text
-- after the hash. CONCURRENTLY keeps TM writes flowing while it builds; a
-- failed build leaves an invalid index behind, so it is dropped first.
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_exact_match_target;
CREATE INDEX CONCURRENTLY idx_tm_exact_match_target
    ON translation_memory (tm_id, split_part(target_language, '-', 1), md5(target_text));

-- What a match from a reversed TM is docked, next to the other match penalties.
ALTER TABLE settings_profiles
    ADD COLUMN IF NOT EXISTS reverse_penalty_pct int NOT NULL DEFAULT 5
    CHECK (reverse_penalty_pct BETWEEN 0 AND 100);

-- The search index holds the target text too (reverse fuzzy matches), so an
-- update that changes it queues the entry for reindexing.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tm_index_outbox_on_update() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    queued boolean := false;
BEGIN
    -- A row moved to another TM leaves its old routing first.
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT o.id, o.tm_id, 'delete'
    FROM tm_old o JOIN tm_new n ON n.id = o.id
    WHERE o.tm_id <> n.tm_id
    ORDER BY o.id;
    queued := FOUND;
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT n.id, n.tm_id, 'upsert'
    FROM tm_new n JOIN tm_old o ON o.id = n.id
    WHERE (n.source_text, n.target_text, n.source_language, n.target_language, n.tm_id, n.status)
          IS DISTINCT FROM (o.source_text, o.target_text, o.source_language, o.target_language, o.tm_id, o.status)
       OR (n.project_id IS DISTINCT FROM o.project_id AND 'pending' IN (n.status, o.status))
    ORDER BY n.id;
    IF queued OR FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tm_index_outbox_on_update() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    queued boolean := false;
BEGIN
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT o.id, o.tm_id, 'delete'
    FROM tm_old o JOIN tm_new n ON n.id = o.id
    WHERE o.tm_id <> n.tm_id
    ORDER BY o.id;
    queued := FOUND;
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT n.id, n.tm_id, 'upsert'
    FROM tm_new n JOIN tm_old o ON o.id = n.id
    WHERE (n.source_text, n.source_language, n.target_language, n.tm_id, n.status)
          IS DISTINCT FROM (o.source_text, o.source_language, o.target_language, o.tm_id, o.status)
       OR (n.project_id IS DISTINCT FROM o.project_id AND 'pending' IN (n.status, o.status))
    ORDER BY n.id;
    IF queued OR FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
ALTER TABLE settings_profiles DROP COLUMN IF EXISTS reverse_penalty_pct;
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_exact_match_target;
