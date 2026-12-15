-- +goose Up
-- The fuzzy TM search index (internal/tmsearch) is a copy of
-- translation_memory. Triggers queue every change to a row the index reads,
-- in the same transaction as the change, so no write path — raw SQL, the
-- tenant purge, a cascade — can bypass it. A worker task drains the queue
-- into the index and deletes what it wrote.
CREATE TABLE tm_index_outbox (
    seq        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    entry_id   bigint      NOT NULL,
    -- The index routes by TM; the row may be gone by the time it is drained.
    tm_id      bigint      NOT NULL,
    op         text        NOT NULL CHECK (op IN ('upsert', 'delete')),
    -- Rejections by the index. At 5 the row is parked: the drain skips it and
    -- `server tm-index-check` reports it.
    attempts   int         NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);
-- The pipeline waits for the rows of the TMs it is about to search.
CREATE INDEX idx_tm_index_outbox_tm ON tm_index_outbox (tm_id, seq);

-- Which database the index belongs to. A dropped and re-created database
-- gets a new id, and the server rebuilds an index that names another one.
-- backfill_index / backfill_after: the Elasticsearch id of the index a
-- backfill is filling and the last entry it copied, so a restarted backfill
-- goes on from there.
CREATE TABLE tm_index_state (
    id             boolean PRIMARY KEY DEFAULT true CHECK (id),
    db_id          uuid    NOT NULL DEFAULT gen_random_uuid(),
    backfill_index text    NOT NULL DEFAULT '',
    backfill_after bigint  NOT NULL DEFAULT 0
);
INSERT INTO tm_index_state DEFAULT VALUES;

-- +goose StatementBegin
CREATE FUNCTION tm_index_outbox_on_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT id, tm_id, 'upsert' FROM tm_new ORDER BY id;
    IF FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- Only a change to what the index holds is queued: the exact-hit counters and
-- target edits are not.
-- +goose StatementBegin
CREATE FUNCTION tm_index_outbox_on_update() RETURNS trigger LANGUAGE plpgsql AS $$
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
    WHERE (n.source_text, n.source_language, n.target_language, n.tm_id)
          IS DISTINCT FROM (o.source_text, o.source_language, o.target_language, o.tm_id)
    ORDER BY n.id;
    IF queued OR FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION tm_index_outbox_on_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT id, tm_id, 'delete' FROM tm_old ORDER BY id;
    IF FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- Statement-level with transition tables: a 100K-row import queues its rows in
-- one INSERT ... SELECT. Transition tables allow no column list, so the update
-- function filters the columns itself.
CREATE TRIGGER tm_index_outbox_insert
    AFTER INSERT ON translation_memory
    REFERENCING NEW TABLE AS tm_new
    FOR EACH STATEMENT EXECUTE FUNCTION tm_index_outbox_on_insert();
CREATE TRIGGER tm_index_outbox_update
    AFTER UPDATE ON translation_memory
    REFERENCING OLD TABLE AS tm_old NEW TABLE AS tm_new
    FOR EACH STATEMENT EXECUTE FUNCTION tm_index_outbox_on_update();
CREATE TRIGGER tm_index_outbox_delete
    AFTER DELETE ON translation_memory
    REFERENCING OLD TABLE AS tm_old
    FOR EACH STATEMENT EXECUTE FUNCTION tm_index_outbox_on_delete();

-- +goose Down
DROP TRIGGER IF EXISTS tm_index_outbox_delete ON translation_memory;
DROP TRIGGER IF EXISTS tm_index_outbox_update ON translation_memory;
DROP TRIGGER IF EXISTS tm_index_outbox_insert ON translation_memory;
DROP FUNCTION IF EXISTS tm_index_outbox_on_delete();
DROP FUNCTION IF EXISTS tm_index_outbox_on_update();
DROP FUNCTION IF EXISTS tm_index_outbox_on_insert();
DROP TABLE IF EXISTS tm_index_state;
DROP TABLE IF EXISTS tm_index_outbox;
