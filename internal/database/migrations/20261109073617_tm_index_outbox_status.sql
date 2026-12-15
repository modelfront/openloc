-- +goose Up
-- The search index filters fuzzy candidates on status and on a pending
-- entry's project, so an update that changes the status, or the project of an
-- entry that is or was pending, queues the entry for reindexing too. A
-- confirmed entry's project is not in the index: relinking it queues nothing.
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
    WHERE (n.source_text, n.source_language, n.target_language, n.tm_id)
          IS DISTINCT FROM (o.source_text, o.source_language, o.target_language, o.tm_id)
    ORDER BY n.id;
    IF queued OR FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
