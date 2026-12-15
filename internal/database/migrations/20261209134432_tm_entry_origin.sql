-- +goose Up
-- Where a TM entry comes from: the editor's confirm path, or a file. The
-- editor's dedupe index keys on it, so created_by can name a person. An
-- editor entry written before this column reads 'import' and holds the
-- marker created_by = 'human' instead.
CREATE TYPE tm_entry_origin AS ENUM ('editor', 'import');

-- The ALTER needs the table's exclusive lock. Waiting for it behind a long
-- transaction would hold up every TM read and write queued behind the ALTER,
-- so the migration gives up after a few seconds instead, and the deploy stops
-- before the rollout; running it again retries.
SET LOCAL lock_timeout = '5s';

-- deploy-safe: a new column with a default, which only adds to the table's catalog; the running code never writes it.
ALTER TABLE translation_memory ADD COLUMN origin tm_entry_origin NOT NULL DEFAULT 'import';

-- +goose Down
ALTER TABLE translation_memory DROP COLUMN origin;
DROP TYPE tm_entry_origin;
